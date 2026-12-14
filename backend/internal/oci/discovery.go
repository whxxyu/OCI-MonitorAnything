package oci

import (
	"context"
	"strings"
	"time"

	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/core"
	"github.com/oracle/oci-go-sdk/v65/identity"
	"github.com/oracle/oci-go-sdk/v65/limits"

	"oci-monitor-anything/internal/protocol"
)

type discoveredComp struct {
	ID   string
	Name string
}

// discoverCompartments lists the root tenancy plus all accessible ACTIVE child compartments (capped at 20).
// Gracefully falls back to the instance compartment + root tenancy if ListCompartments is not permitted.
func discoverCompartments(ctx context.Context, prov common.ConfigurationProvider, region, tenancy, fallbackCompID string) []discoveredComp {
	seen := make(map[string]bool)
	out := make([]discoveredComp, 0, 8)
	add := func(id, name string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		if strings.TrimSpace(name) == "" {
			if id == tenancy {
				name = "root"
			} else {
				name = maskOCID(id)
			}
		}
		out = append(out, discoveredComp{ID: id, Name: name})
	}

	if tenancy != "" {
		add(tenancy, "root")
	}
	if fallbackCompID != "" && fallbackCompID != tenancy {
		add(fallbackCompID, "instance-compartment")
	}

	ic, err := identity.NewIdentityClientWithConfigurationProvider(prov)
	if err != nil || tenancy == "" {
		return out
	}
	if region != "" {
		ic.SetRegion(region)
	}

	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var page *string
	for len(out) < 20 {
		resp, err := ic.ListCompartments(cctx, identity.ListCompartmentsRequest{
			CompartmentId:          common.String(tenancy),
			CompartmentIdInSubtree: common.Bool(true),
			AccessLevel:            identity.ListCompartmentsAccessLevelAccessible,
			LifecycleState:         identity.CompartmentLifecycleStateActive,
			Page:                   page,
		})
		if err != nil {
			break
		}
		for _, c := range resp.Items {
			if c.Id == nil || *c.Id == "" {
				continue
			}
			// Skip ManagedCompartmentForPaaS noise if empty
			name := derefStr(c.Name)
			if strings.EqualFold(name, "ManagedCompartmentForPaaS") {
				continue
			}
			// Update fallback name if matching
			if seen[*c.Id] {
				for i := range out {
					if out[i].ID == *c.Id && name != "" {
						out[i].Name = name
					}
				}
				continue
			}
			if len(out) < 20 {
				add(*c.Id, name)
			}
		}
		if resp.OpcNextPage == nil || *resp.OpcNextPage == "" {
			break
		}
		page = resp.OpcNextPage
	}
	return out
}

// fetchComputeAcrossCompartments scans active compute instances across all discovered compartments.
func fetchComputeAcrossCompartments(
	ctx context.Context,
	prov common.ConfigurationProvider,
	region string,
	comps []discoveredComp,
) (totalOCPU, totalRAM, runningOCPU, runningRAM float64, perCompInstances map[string]int, err error) {
	perCompInstances = make(map[string]int, len(comps))
	client, err := core.NewComputeClientWithConfigurationProvider(prov)
	if err != nil {
		return 0, 0, 0, 0, perCompInstances, err
	}
	if region != "" {
		client.SetRegion(region)
	}

	seenInst := make(map[string]bool)
	anyOK := false
	var lastErr error

	for _, comp := range comps {
		cctx, cancel := context.WithTimeout(ctx, 18*time.Second)
		var page *string
		for {
			resp, lErr := client.ListInstances(cctx, core.ListInstancesRequest{
				CompartmentId: common.String(comp.ID),
				Page:          page,
			})
			if lErr != nil {
				lastErr = lErr
				break
			}
			anyOK = true
			for _, inst := range resp.Items {
				if inst.Id == nil || seenInst[*inst.Id] {
					continue
				}
				if inst.LifecycleState == core.InstanceLifecycleStateTerminated || inst.LifecycleState == core.InstanceLifecycleStateTerminating {
					continue
				}
				seenInst[*inst.Id] = true
				perCompInstances[comp.ID]++

				shape := ""
				if inst.Shape != nil {
					shape = strings.ToLower(*inst.Shape)
				}
				if strings.Contains(shape, "a1") && inst.ShapeConfig != nil {
					var instOCPU, instRAM float64
					if inst.ShapeConfig.Ocpus != nil {
						instOCPU = float64(*inst.ShapeConfig.Ocpus)
					}
					if inst.ShapeConfig.MemoryInGBs != nil {
						instRAM = float64(*inst.ShapeConfig.MemoryInGBs)
					}
					totalOCPU += instOCPU
					totalRAM += instRAM
					if inst.LifecycleState == core.InstanceLifecycleStateRunning || inst.LifecycleState == core.InstanceLifecycleStateStarting {
						runningOCPU += instOCPU
						runningRAM += instRAM
					}
				}
			}
			if resp.OpcNextPage == nil || *resp.OpcNextPage == "" {
				break
			}
			page = resp.OpcNextPage
		}
		cancel()
	}

	if !anyOK && lastErr != nil {
		return 0, 0, 0, 0, perCompInstances, lastErr
	}
	return totalOCPU, totalRAM, runningOCPU, runningRAM, perCompInstances, nil
}

// fetchStorageAndOrphans scans Block & Boot Volumes across all compartments and detects unattached orphan volumes.
func fetchStorageAndOrphans(
	ctx context.Context,
	prov common.ConfigurationProvider,
	region, tenancy string,
	comps []discoveredComp,
) (totalGB float64, orphans []protocol.OrphanVolume, perCompVolumes map[string]int, err error) {
	perCompVolumes = make(map[string]int, len(comps))
	idClient, err := identity.NewIdentityClientWithConfigurationProvider(prov)
	if err != nil {
		return 0, nil, perCompVolumes, err
	}
	if region != "" {
		idClient.SetRegion(region)
	}
	bsClient, err := core.NewBlockstorageClientWithConfigurationProvider(prov)
	if err != nil {
		return 0, nil, perCompVolumes, err
	}
	if region != "" {
		bsClient.SetRegion(region)
	}
	compClient, err := core.NewComputeClientWithConfigurationProvider(prov)
	if err != nil {
		return 0, nil, perCompVolumes, err
	}
	if region != "" {
		compClient.SetRegion(region)
	}

	cctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()

	// Discover Availability Domains once
	var ads []string
	if adsResp, aErr := idClient.ListAvailabilityDomains(cctx, identity.ListAvailabilityDomainsRequest{
		CompartmentId: common.String(tenancy),
	}); aErr == nil {
		for _, ad := range adsResp.Items {
			if ad.Name != nil && *ad.Name != "" {
				ads = append(ads, *ad.Name)
			}
		}
	}

	// 1. Collect all attached Block Volume & Boot Volume OCIDs across compartments
	attachedBlock := make(map[string]bool)
	attachedBoot := make(map[string]bool)
	attachmentsChecked := false

	for _, comp := range comps {
		if vaResp, vaErr := compClient.ListVolumeAttachments(cctx, core.ListVolumeAttachmentsRequest{
			CompartmentId: common.String(comp.ID),
		}); vaErr == nil {
			attachmentsChecked = true
			for _, va := range vaResp.Items {
				st := va.GetLifecycleState()
				if st == core.VolumeAttachmentLifecycleStateAttached || st == core.VolumeAttachmentLifecycleStateAttaching {
					if vid := va.GetVolumeId(); vid != nil && *vid != "" {
						attachedBlock[*vid] = true
					}
				}
			}
		}
		for _, adName := range ads {
			if bvaResp, bvaErr := compClient.ListBootVolumeAttachments(cctx, core.ListBootVolumeAttachmentsRequest{
				AvailabilityDomain: common.String(adName),
				CompartmentId:      common.String(comp.ID),
			}); bvaErr == nil {
				attachmentsChecked = true
				for _, bva := range bvaResp.Items {
					if bva.LifecycleState == core.BootVolumeAttachmentLifecycleStateAttached || bva.LifecycleState == core.BootVolumeAttachmentLifecycleStateAttaching {
						if bva.BootVolumeId != nil && *bva.BootVolumeId != "" {
							attachedBoot[*bva.BootVolumeId] = true
						}
					}
				}
			}
		}
	}

	// 2. Scan Block Volumes & Boot Volumes across compartments, deduplicated by OCID
	seenVol := make(map[string]bool)
	for _, comp := range comps {
		// Block volumes
		if vResp, vErr := bsClient.ListVolumes(cctx, core.ListVolumesRequest{
			CompartmentId: common.String(comp.ID),
		}); vErr == nil {
			for _, v := range vResp.Items {
				if v.Id == nil || seenVol[*v.Id] || v.LifecycleState != core.VolumeLifecycleStateAvailable {
					continue
				}
				seenVol[*v.Id] = true
				perCompVolumes[comp.ID]++
				var sz int64
				if v.SizeInGBs != nil {
					sz = *v.SizeInGBs
					totalGB += float64(sz)
				}
				if attachmentsChecked && !attachedBlock[*v.Id] {
					created := ""
					if v.TimeCreated != nil {
						created = v.TimeCreated.Time.UTC().Format("2006-01-02")
					}
					orphans = append(orphans, protocol.OrphanVolume{
						ID:                 *v.Id,
						Name:               derefStr(v.DisplayName),
						Type:               "block",
						SizeGB:             sz,
						AvailabilityDomain: derefStr(v.AvailabilityDomain),
						CompartmentName:    comp.Name,
						CreatedAt:          created,
					})
				}
			}
		}

		// Boot volumes per AD
		for _, adName := range ads {
			if bResp, bErr := bsClient.ListBootVolumes(cctx, core.ListBootVolumesRequest{
				CompartmentId:      common.String(comp.ID),
				AvailabilityDomain: common.String(adName),
			}); bErr == nil {
				for _, bv := range bResp.Items {
					if bv.Id == nil || seenVol[*bv.Id] || bv.LifecycleState != core.BootVolumeLifecycleStateAvailable {
						continue
					}
					seenVol[*bv.Id] = true
					perCompVolumes[comp.ID]++
					var sz int64
					if bv.SizeInGBs != nil {
						sz = *bv.SizeInGBs
						totalGB += float64(sz)
					}
					if attachmentsChecked && !attachedBoot[*bv.Id] {
						created := ""
						if bv.TimeCreated != nil {
							created = bv.TimeCreated.Time.UTC().Format("2006-01-02")
						}
						orphans = append(orphans, protocol.OrphanVolume{
							ID:                 *bv.Id,
							Name:               derefStr(bv.DisplayName),
							Type:               "boot",
							SizeGB:             sz,
							AvailabilityDomain: adName,
							CompartmentName:    comp.Name,
							CreatedAt:          created,
						})
					}
				}
			}
		}
	}

	return totalGB, orphans, perCompVolumes, nil
}

// fetchServiceLimits queries live OCI Limits API for key compute, storage, and networking quotas.
// Non-fatal if IAM policy does not include `read limits in tenancy`.
func fetchServiceLimits(ctx context.Context, prov common.ConfigurationProvider, region, tenancy string) []protocol.OCILimitItem {
	lc, err := limits.NewLimitsClientWithConfigurationProvider(prov)
	if err != nil || tenancy == "" {
		return nil
	}
	if region != "" {
		lc.SetRegion(region)
	}

	targets := []struct {
		service   string
		limitName string
		label     string
		unit      string
	}{
		{"compute", "standard-a1-core-count", "Ampere A1 OCPU", "OCPU"},
		{"compute", "standard-a1-memory-count", "Ampere A1 Memory", "GB"},
		{"compute", "standard-e2-micro-core-count", "AMD E2.1.Micro", "VM"},
		{"block-storage", "total-storage-gb", "Block & Boot Storage", "GB"},
		{"vcn", "vcn-count", "Virtual Cloud Networks", "VCN"},
		{"vcn", "reserved-public-ip-count", "Reserved Public IPs", "IP"},
	}

	out := make([]protocol.OCILimitItem, 0, len(targets))
	for _, tgt := range targets {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		resp, lErr := lc.ListLimitValues(cctx, limits.ListLimitValuesRequest{
			CompartmentId: common.String(tenancy),
			ServiceName:   common.String(tgt.service),
			Name:          common.String(tgt.limitName),
		})
		cancel()
		if lErr != nil || len(resp.Items) == 0 {
			continue
		}

		// Pick highest/first valid scope entry and aggregate across ADs when scopeType == AD
		var bestVal int64
		var totalUsed, totalAvail float64
		hasAvail := false
		for _, it := range resp.Items {
			if it.Name == nil || !strings.EqualFold(*it.Name, tgt.limitName) || it.Value == nil || *it.Value <= 0 {
				continue
			}
			if *it.Value > bestVal {
				bestVal = *it.Value
			}
			actx, acancel := context.WithTimeout(ctx, 6*time.Second)
			avReq := limits.GetResourceAvailabilityRequest{
				ServiceName:   common.String(tgt.service),
				LimitName:     common.String(tgt.limitName),
				CompartmentId: common.String(tenancy),
			}
			if it.ScopeType == limits.LimitValueSummaryScopeTypeAd && it.AvailabilityDomain != nil && *it.AvailabilityDomain != "" {
				avReq.AvailabilityDomain = it.AvailabilityDomain
			}
			avResp, aErr := lc.GetResourceAvailability(actx, avReq)
			acancel()
			if aErr == nil {
				hasAvail = true
				if avResp.FractionalUsage != nil {
					totalUsed += float64(*avResp.FractionalUsage)
				} else if avResp.Used != nil {
					totalUsed += float64(*avResp.Used)
				}
				if avResp.FractionalAvailability != nil {
					totalAvail += float64(*avResp.FractionalAvailability)
				} else if avResp.Available != nil {
					totalAvail += float64(*avResp.Available)
				}
			}
			if it.ScopeType != limits.LimitValueSummaryScopeTypeAd {
				break
			}
		}

		if bestVal <= 0 {
			continue
		}
		avail := float64(bestVal) - totalUsed
		if hasAvail && totalAvail >= 0 {
			avail = totalAvail
		}
		if avail < 0 {
			avail = 0
		}
		out = append(out, protocol.OCILimitItem{
			Service:   tgt.service,
			Name:      tgt.label,
			LimitName: tgt.limitName,
			Used:      totalUsed,
			Limit:     float64(bestVal),
			Available: avail,
			Unit:      tgt.unit,
		})
	}
	return out
}
