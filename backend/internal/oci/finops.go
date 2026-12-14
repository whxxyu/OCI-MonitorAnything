package oci

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oracle/oci-go-sdk/v65/budget"
	"github.com/oracle/oci-go-sdk/v65/common"
	"github.com/oracle/oci-go-sdk/v65/common/auth"
	"github.com/oracle/oci-go-sdk/v65/core"
	"github.com/oracle/oci-go-sdk/v65/identity"
	"github.com/oracle/oci-go-sdk/v65/limits"
	"github.com/oracle/oci-go-sdk/v65/monitoring"
	"github.com/oracle/oci-go-sdk/v65/usageapi"

	"oci-monitor-anything/internal/protocol"
)

const (
	DefaultBudgetName    = "oci-monitor-anything-free-guard"
	DefaultAlertRuleName = "oci-monitor-anything-spend-alert"
	DefaultBudgetAmount  = 0.01
)

type imdsInstance struct {
	ID            string `json:"id"`
	CompartmentID string `json:"compartmentId"`
	TenantID      string `json:"tenantId"`
	Region        string `json:"canonicalRegionName"`
	DisplayName   string `json:"displayName"`
	Shape         string `json:"shape"`
	ShapeConfig   struct {
		OCPUs       float64 `json:"ocpus"`
		MemoryInGBs float64 `json:"memoryInGBs"`
	} `json:"shapeConfig"`
}

// Collector collects OCI FinOps telemetry, quotas, idle metrics, and budgets natively via OCI Go SDK.
type Collector struct {
	nodeID          string
	autoSetupBudget bool
	budgetAmount    float64
	budgetEmail     string
	budgetName      string
	budgetAlertType string // "ACTUAL" or "FORECAST"
	accountType     string // "payg", "free", or ""/"auto" (auto-detected)

	mu            sync.Mutex
	autoBudgetRan bool
}

func NewCollector(nodeID string) *Collector {
	rawAuto := strings.ToLower(strings.TrimSpace(envOr("AUTO_SETUP_BUDGET", "1")))
	autoBudget := rawAuto != "0" && rawAuto != "false" && rawAuto != "no" && rawAuto != "off"
	amt := DefaultBudgetAmount
	if v := strings.TrimSpace(os.Getenv("BUDGET_AMOUNT")); v != "" {
		if parsed, err := strconv.ParseFloat(v, 64); err == nil && parsed > 0 {
			amt = parsed
		}
	}
	alertType := strings.ToUpper(strings.TrimSpace(envOr("BUDGET_ALERT_TYPE", "ACTUAL")))
	if alertType != "FORECAST" {
		alertType = "ACTUAL"
	}
	return &Collector{
		nodeID:          nodeID,
		autoSetupBudget: autoBudget,
		budgetAmount:    amt,
		budgetEmail:     strings.TrimSpace(os.Getenv("BUDGET_EMAIL")),
		budgetName:      envOr("BUDGET_NAME", DefaultBudgetName),
		budgetAlertType: alertType,
		accountType:     strings.ToLower(strings.TrimSpace(os.Getenv("OCI_ACCOUNT_TYPE"))),
	}
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func (c *Collector) getProvider() (common.ConfigurationProvider, error) {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("OCI_AUTH")), "config") {
		cfgFile := strings.TrimSpace(os.Getenv("OCI_CONFIG_FILE"))
		profile := envOr("OCI_PROFILE", "DEFAULT")
		if cfgFile != "" {
			return common.ConfigurationProviderFromFileWithProfile(cfgFile, profile, "")
		}
		return common.DefaultConfigProvider(), nil
	}
	prov, err := auth.InstancePrincipalConfigurationProvider()
	if err == nil {
		return prov, nil
	}
	// Fallback to ~/.oci/config if present
	if cfgProv := common.DefaultConfigProvider(); cfgProv != nil {
		if _, kErr := cfgProv.TenancyOCID(); kErr == nil {
			return cfgProv, nil
		}
	}
	return nil, err
}

func fetchIMDSInstance(ctx context.Context) (imdsInstance, error) {
	var inst imdsInstance
	req, err := http.NewRequestWithContext(ctx, "GET", "http://169.254.169.254/opc/v2/instance/", nil)
	if err != nil {
		return inst, err
	}
	req.Header.Set("Authorization", "Bearer Oracle")
	client := &http.Client{Timeout: 2500 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return inst, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return inst, fmt.Errorf("imds status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return inst, err
	}
	if err := json.Unmarshal(b, &inst); err != nil {
		return inst, err
	}
	return inst, nil
}

func (c *Collector) resolveTenancyAndRegion(ctx context.Context, prov common.ConfigurationProvider) (imdsInstance, string, string) {
	inst, _ := fetchIMDSInstance(ctx)
	tenancy := strings.TrimSpace(inst.TenantID)
	region := strings.TrimSpace(inst.Region)

	if tenancy == "" {
		if v := strings.TrimSpace(os.Getenv("OCI_TENANCY_ID")); v != "" {
			tenancy = v
		} else if tf := strings.TrimSpace(os.Getenv("OCI_TENANCY_FILE")); tf != "" {
			if b, err := os.ReadFile(tf); err == nil {
				tenancy = strings.TrimSpace(string(b))
			}
		} else if prov != nil {
			if t, err := prov.TenancyOCID(); err == nil && strings.TrimSpace(t) != "" {
				tenancy = strings.TrimSpace(t)
			}
		}
	}
	if region == "" && prov != nil {
		if r, err := prov.Region(); err == nil {
			region = strings.TrimSpace(r)
		}
	}
	return inst, tenancy, region
}

// Collect gathers full OCI Always Free FinOps snapshot purely via OCI Go SDK.
func (c *Collector) Collect(ctx context.Context) protocol.FinOpsSnapshot {
	snap := protocol.FinOpsSnapshot{
		NodeID:         c.nodeID,
		TS:             time.Now().Unix(),
		Currency:       "USD",
		Account:        "payg",
		CostSeries:     []protocol.DailyCost{},
		Budgets:        []protocol.BudgetItem{},
		Sections:       []protocol.FinOpsSection{},
		Alerts:         []string{},
		Errors:         []string{},
		Status:         "ok",
		IdleSafe:       true,
		OCPULimit:      4,
		RAMGBLimit:     24,
		StorageLimitGB: 200,
		EgressLimitGB:  10240,
		Source:         "oci-sdk",
	}

	prov, err := c.getProvider()
	inst, tenancy, region := c.resolveTenancyAndRegion(ctx, prov)
	snap.Region = region
	if inst.ShapeConfig.OCPUs > 0 {
		snap.OCPUUsed = inst.ShapeConfig.OCPUs
	}
	if inst.ShapeConfig.MemoryInGBs > 0 {
		snap.RAMGBUsed = inst.ShapeConfig.MemoryInGBs
	}

	if err != nil || tenancy == "" {
		snap.Status = "no_iam"
		snap.IAMConfigured = false
		snap.Source = "no-iam"
		// Even before IAM is wired, reflect realistic tier from IMDS shape / explicit config
		tier, src := resolveAccountTier(c.accountType, 0, 0, 0, snap.OCPUUsed, snap.RAMGBUsed, 0, 0)
		ApplyAccountTier(&snap, tier, src)
		if err != nil {
			snap.ErrorMsg = "OCI Instance Principal / IAM not configured: " + err.Error()
		} else {
			snap.ErrorMsg = "OCI tenancy OCID unavailable (non-OCI host or IMDS unreachable)"
		}
		return snap
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	anySuccess := false

	var rawOCPUH, rawGBH float64
	var hasA1Hours bool
	var runningOCPU, runningRAM float64
	var limitA1OCPU, limitA1RAM int64
	var regionCount int

	// 1. Usage API: 30d daily cost + yesterday + MTD + raw A1 monthly hours
	wg.Add(1)
	go func() {
		defer wg.Done()
		uClient, err := usageapi.NewUsageapiClientWithConfigurationProvider(prov)
		if err != nil {
			mu.Lock()
			snap.Errors = append(snap.Errors, "usageapi init: "+err.Error())
			mu.Unlock()
			return
		}
		if region != "" {
			uClient.SetRegion(region)
		}
		series, curr, mtd, yest, err := fetchDailyCost30d(ctx, uClient, tenancy)
		if err != nil {
			mu.Lock()
			snap.Errors = append(snap.Errors, "usage-cost: "+err.Error())
			mu.Unlock()
		} else {
			mu.Lock()
			anySuccess = true
			snap.CostSeries = series
			if curr != "" {
				snap.Currency = curr
			}
			snap.CostMTD = mtd
			snap.CostYesterday = yest
			mu.Unlock()
		}

		// Monthly A1 compute hours (raw OCPU-h & GB-h; limits applied once account tier is resolved)
		if ocpuH, gbH, ok, err := fetchA1MonthlyHoursRaw(ctx, uClient, tenancy); err == nil && ok {
			mu.Lock()
			anySuccess = true
			rawOCPUH = ocpuH
			rawGBH = gbH
			hasA1Hours = true
			mu.Unlock()
		}
	}()

	// 1b. Account Tier Signals + Live OCI Service Limits (if permitted) + Subscribed Regions
	wg.Add(1)
	go func() {
		defer wg.Done()
		limOCPU, limRAM, regCnt := detectAccountTierSignals(ctx, prov, region, tenancy)
		svcLimits := fetchServiceLimits(ctx, prov, region, tenancy)
		mu.Lock()
		limitA1OCPU = limOCPU
		limitA1RAM = limRAM
		regionCount = regCnt
		if len(svcLimits) > 0 {
			snap.ServiceLimits = svcLimits
		}
		mu.Unlock()
	}()

	// 2. Auto-discover Compartments + Compute & Block/Boot Storage + Orphan Volume Detector across tenancy
	wg.Add(1)
	go func() {
		defer wg.Done()
		compID := inst.CompartmentID
		if compID == "" {
			compID = tenancy
		}
		comps := discoverCompartments(ctx, prov, region, tenancy, compID)
		ocpu, ramGB, runOCPU, runRAM, compInstCounts, errC := fetchComputeAcrossCompartments(ctx, prov, region, comps)
		if errC == nil && (ocpu > 0 || ramGB > 0) {
			mu.Lock()
			anySuccess = true
			snap.OCPUUsed = ocpu
			snap.RAMGBUsed = ramGB
			runningOCPU = runOCPU
			runningRAM = runRAM
			mu.Unlock()
		}
		diskGB, orphans, compVolCounts, errS := fetchStorageAndOrphans(ctx, prov, region, tenancy, comps)
		if errS == nil && diskGB > 0 {
			mu.Lock()
			anySuccess = true
			snap.StorageUsedGB = diskGB
			mu.Unlock()
		}

		compInfos := make([]protocol.CompartmentInfo, 0, len(comps))
		for _, dc := range comps {
			ci := compInstCounts[dc.ID]
			cv := compVolCounts[dc.ID]
			if dc.ID == tenancy || dc.ID == compID || ci > 0 || cv > 0 {
				compInfos = append(compInfos, protocol.CompartmentInfo{
					ID:        dc.ID,
					Name:      dc.Name,
					Instances: ci,
					Volumes:   cv,
				})
			}
		}
		mu.Lock()
		snap.Compartments = compInfos
		snap.OrphanVolumes = orphans
		mu.Unlock()
	}()

	// 3. Monitoring API: Egress MTD + 7d p95 Idle Reclaim Guardrail
	wg.Add(1)
	go func() {
		defer wg.Done()
		mClient, err := monitoring.NewMonitoringClientWithConfigurationProvider(prov)
		if err != nil {
			mu.Lock()
			snap.Errors = append(snap.Errors, "monitoring init: "+err.Error())
			mu.Unlock()
			return
		}
		if region != "" {
			mClient.SetRegion(region)
		}
		compID := inst.CompartmentID
		if compID == "" {
			compID = tenancy
		}
		if egGB, err := fetchEgressMTD(ctx, mClient, compID); err == nil {
			mu.Lock()
			anySuccess = true
			snap.EgressUsedGB = egGB
			mu.Unlock()
		} else {
			mu.Lock()
			snap.Errors = append(snap.Errors, "egress: "+err.Error())
			mu.Unlock()
		}

		if inst.ID != "" {
			cpuP95, ramP95, err := fetchIdle7dP95(ctx, mClient, compID, inst.ID)
			if err == nil {
				mu.Lock()
				anySuccess = true
				snap.IdleCPUP95 = cpuP95
				snap.IdleRAMP95 = ramP95
				if cpuP95 != nil && ramP95 != nil {
					snap.IdleSafe = (*cpuP95 >= 20.0) || (*ramP95 >= 20.0)
				}
				mu.Unlock()
			}
		}
	}()

	// 4. Budgets API (+ Idempotent Auto-Setup $0.01 Email Guard on first run)
	wg.Add(1)
	go func() {
		defer wg.Done()
		bClient, err := budget.NewBudgetClientWithConfigurationProvider(prov)
		if err != nil {
			mu.Lock()
			snap.Errors = append(snap.Errors, "budget init: "+err.Error())
			mu.Unlock()
			return
		}
		if region != "" {
			bClient.SetRegion(region)
		}
		budgets, err := fetchBudgetsSDK(ctx, bClient, tenancy)
		if err != nil {
			mu.Lock()
			snap.Errors = append(snap.Errors, "budgets: "+err.Error())
			mu.Unlock()
			return
		}
		mu.Lock()
		anySuccess = true
		snap.BudgetWritable = true
		mu.Unlock()

		// Auto-setup $0.01 guard once if zero active budgets exist
		c.mu.Lock()
		shouldAuto := c.autoSetupBudget && !c.autoBudgetRan && len(budgets) == 0
		if shouldAuto {
			c.autoBudgetRan = true
		}
		c.mu.Unlock()

		if shouldAuto {
			email := c.budgetEmail
			if email == "" {
				email = detectConsoleEmail(ctx, prov, region, tenancy)
			}
			if email != "" {
				if _, err := upsertBudgetWithClient(ctx, bClient, tenancy, protocol.RPCUpsertBudgetRequest{
					Name:     c.budgetName,
					Amount:   c.budgetAmount,
					Email:    email,
					RuleType: c.budgetAlertType,
				}); err == nil {
					if refreshed, rErr := fetchBudgetsSDK(ctx, bClient, tenancy); rErr == nil {
						budgets = refreshed
					}
				} else if isAuthError(err) {
					mu.Lock()
					snap.BudgetWritable = false
					mu.Unlock()
				}
			}
		}

		mu.Lock()
		snap.Budgets = budgets
		mu.Unlock()
	}()

	wg.Wait()

	// Resolve Free Tier (2 OCPU / 12 GB · 1,500/9,000h) vs PAYG (4 OCPU / 24 GB · 3,000/18,000h)
	tier, tierSource := resolveAccountTier(
		c.accountType,
		limitA1OCPU,
		limitA1RAM,
		regionCount,
		snap.OCPUUsed,
		snap.RAMGBUsed,
		snap.CostMTD,
		snap.CostYesterday,
	)
	_, _, ocpuHourLimit, gbHourLimit := AccountTierLimits(tier)
	if hasA1Hours {
		projRateOCPU := runningOCPU
		projRateRAM := runningRAM
		if projRateOCPU <= 0 {
			projRateOCPU = snap.OCPUUsed
		}
		if projRateRAM <= 0 {
			projRateRAM = snap.RAMGBUsed
		}
		if sec := BuildA1HoursSection(rawOCPUH, rawGBH, projRateOCPU, projRateRAM, ocpuHourLimit, gbHourLimit, time.Now().UTC()); sec != nil {
			snap.Sections = append(snap.Sections, *sec)
		}
	}
	ApplyAccountTier(&snap, tier, tierSource)

	snap.IAMConfigured = anySuccess
	if !anySuccess && len(snap.Errors) > 0 {
		snap.Status = "no_iam"
		snap.ErrorMsg = strings.Join(snap.Errors, "; ")
	}
	return snap
}

// UpsertBudget creates or updates the active OCI budget and email alert rule on this tenancy.
func (c *Collector) UpsertBudget(ctx context.Context, req protocol.RPCUpsertBudgetRequest) (protocol.RPCUpsertBudgetResponse, error) {
	if req.Amount <= 0 || req.Amount > 1000000 {
		return protocol.RPCUpsertBudgetResponse{OK: false, Message: "invalid budget amount"}, fmt.Errorf("invalid budget amount: %.2f", req.Amount)
	}
	prov, err := c.getProvider()
	if err != nil {
		return protocol.RPCUpsertBudgetResponse{OK: false, Message: err.Error()}, err
	}
	_, tenancy, region := c.resolveTenancyAndRegion(ctx, prov)
	if tenancy == "" {
		return protocol.RPCUpsertBudgetResponse{OK: false, Message: "tenancy OCID not found"}, fmt.Errorf("tenancy OCID not found")
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		email = detectConsoleEmail(ctx, prov, region, tenancy)
	}
	if email == "" {
		return protocol.RPCUpsertBudgetResponse{OK: false, Message: "recipient email is required"}, fmt.Errorf("recipient email is required")
	}
	req.Email = email
	if strings.TrimSpace(req.Name) == "" {
		req.Name = c.budgetName
	}
	if strings.TrimSpace(req.RuleType) == "" {
		req.RuleType = "ACTUAL"
	}

	bClient, err := budget.NewBudgetClientWithConfigurationProvider(prov)
	if err != nil {
		return protocol.RPCUpsertBudgetResponse{OK: false, Message: err.Error()}, err
	}
	if region != "" {
		bClient.SetRegion(region)
	}

	item, err := upsertBudgetWithClient(ctx, bClient, tenancy, req)
	if err != nil {
		return protocol.RPCUpsertBudgetResponse{OK: false, Message: err.Error()}, err
	}
	return protocol.RPCUpsertBudgetResponse{
		OK:      true,
		Budget:  item,
		Message: fmt.Sprintf("Budget %s updated to %.2f (%s -> %s)", item.Name, req.Amount, req.RuleType, req.Email),
	}, nil
}

// CheckResult represents one preflight diagnostic item for `--check-oci`.
type CheckResult struct {
	Name   string
	OK     bool
	Detail string
}

// RunPreflightCheck tests IMDSv2, Instance Principal, Usage API, Monitoring, Compute, Budgets, and IAM Email.
func (c *Collector) RunPreflightCheck(ctx context.Context) []CheckResult {
	var out []CheckResult

	inst, imdsErr := fetchIMDSInstance(ctx)
	if imdsErr == nil && inst.ID != "" {
		out = append(out, CheckResult{
			Name:   "OCI IMDSv2 Metadata",
			OK:     true,
			Detail: fmt.Sprintf("region=%s shape=%s (%.0f OCPU / %.0f GB)", inst.Region, inst.Shape, inst.ShapeConfig.OCPUs, inst.ShapeConfig.MemoryInGBs),
		})
	} else {
		out = append(out, CheckResult{Name: "OCI IMDSv2 Metadata", OK: false, Detail: fmt.Sprintf("not on OCI or IMDS blocked (%v)", imdsErr)})
	}

	prov, pErr := c.getProvider()
	if pErr != nil {
		out = append(out, CheckResult{Name: "Instance Principal Auth", OK: false, Detail: pErr.Error()})
		return out
	}
	out = append(out, CheckResult{Name: "Instance Principal Auth", OK: true, Detail: "provider initialized"})

	_, tenancy, region := c.resolveTenancyAndRegion(ctx, prov)
	if tenancy == "" {
		out = append(out, CheckResult{Name: "Tenancy OCID", OK: false, Detail: "missing tenancy OCID"})
		return out
	}
	out = append(out, CheckResult{Name: "Tenancy OCID", OK: true, Detail: maskOCID(tenancy)})

	// Usage API
	if uClient, err := usageapi.NewUsageapiClientWithConfigurationProvider(prov); err == nil {
		if region != "" {
			uClient.SetRegion(region)
		}
		_, curr, mtd, yest, err := fetchDailyCost30d(ctx, uClient, tenancy)
		if err == nil {
			out = append(out, CheckResult{Name: "OCI Usage API (read usage-reports)", OK: true, Detail: fmt.Sprintf("MTD=%s %.2f, Yesterday=%s %.2f", curr, mtd, curr, yest)})
		} else {
			out = append(out, CheckResult{Name: "OCI Usage API (read usage-reports)", OK: false, Detail: err.Error()})
		}
	}

	// Monitoring API
	if mClient, err := monitoring.NewMonitoringClientWithConfigurationProvider(prov); err == nil {
		if region != "" {
			mClient.SetRegion(region)
		}
		compID := inst.CompartmentID
		if compID == "" {
			compID = tenancy
		}
		eg, err := fetchEgressMTD(ctx, mClient, compID)
		if err == nil {
			out = append(out, CheckResult{Name: "OCI Monitoring API (read metrics)", OK: true, Detail: fmt.Sprintf("Egress MTD=%.2f GB", eg)})
		} else {
			out = append(out, CheckResult{Name: "OCI Monitoring API (read metrics)", OK: false, Detail: err.Error()})
		}
	}

	// Budgets API
	if bClient, err := budget.NewBudgetClientWithConfigurationProvider(prov); err == nil {
		if region != "" {
			bClient.SetRegion(region)
		}
		budgets, err := fetchBudgetsSDK(ctx, bClient, tenancy)
		if err == nil {
			out = append(out, CheckResult{Name: "OCI Budgets API (usage-budgets)", OK: true, Detail: fmt.Sprintf("%d active budget(s)", len(budgets))})
		} else {
			out = append(out, CheckResult{Name: "OCI Budgets API (usage-budgets)", OK: false, Detail: err.Error()})
		}
	}

	// IAM Console Email auto-detect
	email := detectConsoleEmail(ctx, prov, region, tenancy)
	if email != "" {
		out = append(out, CheckResult{Name: "OCI IAM Email Detection (read users)", OK: true, Detail: email})
	} else {
		out = append(out, CheckResult{Name: "OCI IAM Email Detection (read users)", OK: false, Detail: "optional — set BUDGET_EMAIL explicitly if needed"})
	}

	// Account Tier detection (Free Tier 2/12 vs PAYG 4/24)
	limOCPU, limRAM, regCnt := detectAccountTierSignals(ctx, prov, region, tenancy)
	compID := inst.CompartmentID
	if compID == "" {
		compID = tenancy
	}
	ocpuUsed, ramUsed, _, _, _ := fetchComputeCapacity(ctx, prov, region, compID)
	if ocpuUsed == 0 {
		ocpuUsed = inst.ShapeConfig.OCPUs
	}
	if ramUsed == 0 {
		ramUsed = inst.ShapeConfig.MemoryInGBs
	}
	tier, src := resolveAccountTier(c.accountType, limOCPU, limRAM, regCnt, ocpuUsed, ramUsed, 0, 0)
	ocpuLim, ramLim, ocpuHLim, gbHLim := AccountTierLimits(tier)
	tierName := "PAYG"
	if tier == "free" {
		tierName = "FREE TIER"
	}
	detail := fmt.Sprintf("%s (%.0f OCPU / %.0f GB · %.0f OCPU-h / %.0f GB-h) [%s]", tierName, ocpuLim, ramLim, ocpuHLim, gbHLim, src)
	if limOCPU > 0 {
		detail += fmt.Sprintf(" (OCI A1 limit=%d OCPU)", limOCPU)
	}
	out = append(out, CheckResult{Name: "OCI Account Tier (Free Tier vs PAYG)", OK: true, Detail: detail})

	return out
}

func maskOCID(id string) string {
	if len(id) <= 28 {
		return id
	}
	return id[:20] + "..." + id[len(id)-6:]
}

func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "notauthorized") || strings.Contains(s, "403") || strings.Contains(s, "401")
}

func fetchDailyCost30d(ctx context.Context, client usageapi.UsageapiClient, tenancy string) ([]protocol.DailyCost, string, float64, float64, error) {
	now := time.Now().UTC()
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	start := end.AddDate(0, 0, -30)

	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	resp, err := client.RequestSummarizedUsages(cctx, usageapi.RequestSummarizedUsagesRequest{
		RequestSummarizedUsagesDetails: usageapi.RequestSummarizedUsagesDetails{
			TenantId:         common.String(tenancy),
			TimeUsageStarted: &common.SDKTime{Time: start},
			TimeUsageEnded:   &common.SDKTime{Time: end},
			Granularity:      usageapi.RequestSummarizedUsagesDetailsGranularityDaily,
			QueryType:        usageapi.RequestSummarizedUsagesDetailsQueryTypeCost,
		},
	})
	if err != nil {
		return nil, "", 0, 0, err
	}

	days := make(map[string]float64)
	currency := ""
	for _, it := range resp.Items {
		if it.TimeUsageStarted != nil {
			d := it.TimeUsageStarted.Time.UTC().Format("2006-01-02")
			if it.ComputedAmount != nil {
				days[d] += float64(*it.ComputedAmount)
			}
		}
		if it.Currency != nil && strings.TrimSpace(*it.Currency) != "" {
			currency = strings.TrimSpace(*it.Currency)
		}
	}
	if currency == "" {
		currency = "USD"
	}

	lastDay := end.AddDate(0, 0, -2)
	series := make([]protocol.DailyCost, 0, 30)
	for i := 29; i >= 0; i-- {
		k := lastDay.AddDate(0, 0, -i).Format("2006-01-02")
		series = append(series, protocol.DailyCost{Date: k, Cost: round4(days[k])})
	}
	sort.Slice(series, func(i, j int) bool { return series[i].Date < series[j].Date })

	thisMonth := now.Format("2006-01")
	var mtd float64
	for d, v := range days {
		if strings.HasPrefix(d, thisMonth) {
			mtd += v
		}
	}
	yestKey := lastDay.Format("2006-01-02")
	return series, currency, round4(mtd), round4(days[yestKey]), nil
}

// AccountTierLimits delegates to protocol.AccountTierLimits.
func AccountTierLimits(tier string) (ocpuLim, ramLim, ocpuHourLim, gbHourLim float64) {
	return protocol.AccountTierLimits(tier)
}

// ApplyAccountTier delegates to protocol.ApplyAccountTier.
func ApplyAccountTier(snap *protocol.FinOpsSnapshot, tier, source string) {
	protocol.ApplyAccountTier(snap, tier, source)
}

func resolveAccountTier(manualTier string, limitA1OCPU, limitA1RAM int64, regionCount int, ocpuUsed, ramUsed, costMTD, costYest float64) (string, string) {
	m := strings.ToLower(strings.TrimSpace(manualTier))
	switch m {
	case "free", "free_tier", "free-tier", "always_free", "always-free":
		return "free", "manual"
	case "payg", "paid":
		return "payg", "manual"
	}
	// 1. Authoritative OCI Limits API (requires optional `read limits in tenancy` policy)
	if limitA1OCPU > 0 {
		if limitA1OCPU <= 2 {
			return "free", "limits-api"
		}
		return "payg", "limits-api"
	}
	if limitA1RAM > 0 {
		if limitA1RAM <= 12 {
			return "free", "limits-api"
		}
		return "payg", "limits-api"
	}
	// 2. Provisioned A1 capacity beyond Free Tier hard cap (2 OCPU / 12 GB) => strictly PAYG
	if ocpuUsed > 2.01 || ramUsed > 12.01 {
		return "payg", "auto-capacity"
	}
	// 3. Multiple subscribed regions => strictly PAYG (Free Tier allows 1 home region only)
	if regionCount > 1 {
		return "payg", "auto-regions"
	}
	// 4. Real billed spend > 0 => PAYG
	if costMTD > 0.001 || costYest > 0.001 {
		return "payg", "auto-spend"
	}
	// 5. Conservative default when running <=2 OCPU / <=12 GB on 1 region with $0 billed
	return "free", "auto-default"
}

func detectAccountTierSignals(ctx context.Context, prov common.ConfigurationProvider, region, tenancy string) (limitA1OCPU, limitA1RAM int64, regionCount int) {
	// A. Query OCI Limits API directly by exact limit name (non-fatal if `read limits in tenancy` is not granted).
	// Filtering by Name avoids 100-item default pagination truncation and avoids matching reserved/regional counts.
	if lc, err := limits.NewLimitsClientWithConfigurationProvider(prov); err == nil {
		if region != "" {
			lc.SetRegion(region)
		}
		queryExactLimit := func(limitName string) int64 {
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			resp, lErr := lc.ListLimitValues(cctx, limits.ListLimitValuesRequest{
				CompartmentId: common.String(tenancy),
				ServiceName:   common.String("compute"),
				Name:          common.String(limitName),
			})
			if lErr != nil {
				return 0
			}
			var maxVal int64
			for _, it := range resp.Items {
				if it.Name == nil || it.Value == nil || *it.Value <= 0 {
					continue
				}
				if strings.EqualFold(*it.Name, limitName) && *it.Value > maxVal {
					maxVal = *it.Value
				}
			}
			return maxVal
		}
		limitA1OCPU = queryExactLimit("standard-a1-core-count")
		limitA1RAM = queryExactLimit("standard-a1-memory-count")
	}

	// B. Count subscribed regions (Free Tier strictly limited to 1 home region)
	if ic, err := identity.NewIdentityClientWithConfigurationProvider(prov); err == nil {
		if region != "" {
			ic.SetRegion(region)
		}
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		rs, rErr := ic.ListRegionSubscriptions(cctx, identity.ListRegionSubscriptionsRequest{
			TenancyId: common.String(tenancy),
		})
		cancel()
		if rErr == nil {
			regionCount = len(rs.Items)
		}
	}
	return limitA1OCPU, limitA1RAM, regionCount
}

func fetchA1MonthlyHoursRaw(ctx context.Context, client usageapi.UsageapiClient, tenancy string) (ocpuH, gbH float64, ok bool, err error) {
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	if !end.After(monthStart) {
		end = monthStart.AddDate(0, 0, 1)
	}

	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	resp, err := client.RequestSummarizedUsages(cctx, usageapi.RequestSummarizedUsagesRequest{
		RequestSummarizedUsagesDetails: usageapi.RequestSummarizedUsagesDetails{
			TenantId:         common.String(tenancy),
			TimeUsageStarted: &common.SDKTime{Time: monthStart},
			TimeUsageEnded:   &common.SDKTime{Time: end},
			Granularity:      usageapi.RequestSummarizedUsagesDetailsGranularityMonthly,
			QueryType:        usageapi.RequestSummarizedUsagesDetailsQueryTypeUsage,
			GroupBy:          []string{"skuName", "unit"},
		},
	})
	if err != nil {
		return 0, 0, false, err
	}

	for _, it := range resp.Items {
		if it.SkuName == nil || it.ComputedQuantity == nil {
			continue
		}
		sku := strings.ToLower(*it.SkuName)
		if !strings.Contains(sku, "ampere") && !strings.Contains(sku, "a1") {
			continue
		}
		q := float64(*it.ComputedQuantity)
		if strings.Contains(sku, "memory") {
			gbH += q
		} else {
			ocpuH += q
		}
	}
	if ocpuH == 0 && gbH == 0 {
		return 0, 0, false, nil
	}
	return ocpuH, gbH, true, nil
}

// BuildA1HoursSection formats monthly A1 compute hours with accurate end-of-month projection.
// When active running A1 capacity is known, projects exact 24/7 burn through month-end (UTC):
//
//	projected = used + (runningCapacity * remainingHoursInMonth)
//
// Falls back to linear month-to-date extrapolation only when active capacity is unavailable.
func BuildA1HoursSection(ocpuH, gbH, runningOCPU, runningRAM, ocpuLim, gbLim float64, now time.Time) *protocol.FinOpsSection {
	if ocpuH == 0 && gbH == 0 {
		return nil
	}
	nowUTC := now.UTC()
	monthStart := time.Date(nowUTC.Year(), nowUTC.Month(), 1, 0, 0, 0, 0, time.UTC)
	nextMonth := monthStart.AddDate(0, 1, 0)
	remainingHours := nextMonth.Sub(nowUTC).Hours()
	if remainingHours < 0 {
		remainingHours = 0
	}

	daysInMonth := nextMonth.Sub(monthStart).Hours() / 24.0
	elapsedDays := nowUTC.Sub(monthStart).Hours() / 24.0
	if elapsedDays < 0.25 {
		elapsedDays = 0.25
	}

	var projOCPU, projGB float64
	if runningOCPU > 0 {
		projOCPU = ocpuH + runningOCPU*remainingHours
	} else {
		projOCPU = ocpuH / elapsedDays * daysInMonth
	}
	if runningRAM > 0 {
		projGB = gbH + runningRAM*remainingHours
	} else {
		projGB = gbH / elapsedDays * daysInMonth
	}

	statusOCPU := "ok"
	if projOCPU > ocpuLim {
		statusOCPU = "warn"
	}
	statusGB := "ok"
	if projGB > gbLim {
		statusGB = "warn"
	}

	return &protocol.FinOpsSection{
		ID:      "a1_hours",
		Title:   "A1 Compute Hours (MTD)",
		Columns: []string{"Metric", "Used", "Projected", "Free Limit"},
		Rows: []protocol.FinOpsSectionRow{
			{
				Cells:  []string{"OCPU-h", fmtCommaInt(ocpuH), fmtCommaInt(projOCPU), fmtCommaInt(ocpuLim)},
				Status: statusOCPU,
				Values: map[string]interface{}{"used": math.Round(ocpuH), "projected": math.Round(projOCPU), "limit": ocpuLim},
			},
			{
				Cells:  []string{"GB-h", fmtCommaInt(gbH), fmtCommaInt(projGB), fmtCommaInt(gbLim)},
				Status: statusGB,
				Values: map[string]interface{}{"used": math.Round(gbH), "projected": math.Round(projGB), "limit": gbLim},
			},
		},
	}
}

func fetchComputeCapacity(ctx context.Context, prov common.ConfigurationProvider, region, compartmentID string) (totalOCPU, totalRAM, runningOCPU, runningRAM float64, err error) {
	client, err := core.NewComputeClientWithConfigurationProvider(prov)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	if region != "" {
		client.SetRegion(region)
	}
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var page *string
	for {
		resp, err := client.ListInstances(cctx, core.ListInstancesRequest{
			CompartmentId: common.String(compartmentID),
			Page:          page,
		})
		if err != nil {
			return totalOCPU, totalRAM, runningOCPU, runningRAM, err
		}
		for _, inst := range resp.Items {
			if inst.LifecycleState == core.InstanceLifecycleStateTerminated || inst.LifecycleState == core.InstanceLifecycleStateTerminating {
				continue
			}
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
	return totalOCPU, totalRAM, runningOCPU, runningRAM, nil
}

func fetchStorageCapacity(ctx context.Context, prov common.ConfigurationProvider, region, tenancy, compartmentID string) (float64, error) {
	idClient, err := identity.NewIdentityClientWithConfigurationProvider(prov)
	if err != nil {
		return 0, err
	}
	if region != "" {
		idClient.SetRegion(region)
	}
	bsClient, err := core.NewBlockstorageClientWithConfigurationProvider(prov)
	if err != nil {
		return 0, err
	}
	if region != "" {
		bsClient.SetRegion(region)
	}

	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var totalGB float64
	// Block volumes (region-wide)
	if vResp, err := bsClient.ListVolumes(cctx, core.ListVolumesRequest{
		CompartmentId: common.String(compartmentID),
	}); err == nil {
		for _, v := range vResp.Items {
			if v.LifecycleState == core.VolumeLifecycleStateAvailable && v.SizeInGBs != nil {
				totalGB += float64(*v.SizeInGBs)
			}
		}
	}

	// Boot volumes per AD
	adsResp, err := idClient.ListAvailabilityDomains(cctx, identity.ListAvailabilityDomainsRequest{
		CompartmentId: common.String(tenancy),
	})
	if err != nil {
		return totalGB, err
	}
	for _, ad := range adsResp.Items {
		if ad.Name == nil {
			continue
		}
		if bResp, err := bsClient.ListBootVolumes(cctx, core.ListBootVolumesRequest{
			CompartmentId:      common.String(compartmentID),
			AvailabilityDomain: ad.Name,
		}); err == nil {
			for _, bv := range bResp.Items {
				if bv.LifecycleState == core.BootVolumeLifecycleStateAvailable && bv.SizeInGBs != nil {
					totalGB += float64(*bv.SizeInGBs)
				}
			}
		}
	}
	return totalGB, nil
}

func fetchEgressMTD(ctx context.Context, client monitoring.MonitoringClient, compartmentID string) (float64, error) {
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	resp, err := client.SummarizeMetricsData(cctx, monitoring.SummarizeMetricsDataRequest{
		CompartmentId: common.String(compartmentID),
		SummarizeMetricsDataDetails: monitoring.SummarizeMetricsDataDetails{
			Namespace: common.String("oci_vcn"),
			Query:     common.String("VnicToNetworkBytes[1h].sum()"),
			StartTime: &common.SDKTime{Time: monthStart},
			EndTime:   &common.SDKTime{Time: now},
		},
	})
	if err != nil {
		return 0, err
	}

	var totalBytes float64
	for _, item := range resp.Items {
		for _, pt := range item.AggregatedDatapoints {
			if pt.Value != nil {
				totalBytes += *pt.Value
			}
		}
	}
	return math.Round(totalBytes/(1024*1024*1024)*100) / 100.0, nil
}

func fetchIdle7dP95(ctx context.Context, client monitoring.MonitoringClient, compartmentID, instanceID string) (*float64, *float64, error) {
	now := time.Now().UTC()
	start := now.AddDate(0, 0, -7)

	queryP95 := func(metricName string) (*float64, error) {
		cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		q := fmt.Sprintf(`%s[1h]{resourceId = "%s"}.mean()`, metricName, instanceID)
		resp, err := client.SummarizeMetricsData(cctx, monitoring.SummarizeMetricsDataRequest{
			CompartmentId: common.String(compartmentID),
			SummarizeMetricsDataDetails: monitoring.SummarizeMetricsDataDetails{
				Namespace: common.String("oci_computeagent"),
				Query:     common.String(q),
				StartTime: &common.SDKTime{Time: start},
				EndTime:   &common.SDKTime{Time: now},
			},
		})
		if err != nil {
			return nil, err
		}
		var vals []float64
		for _, item := range resp.Items {
			for _, pt := range item.AggregatedDatapoints {
				if pt.Value != nil {
					vals = append(vals, *pt.Value)
				}
			}
		}
		if len(vals) == 0 {
			return nil, fmt.Errorf("no %s datapoints", metricName)
		}
		v := math.Round(percentile95(vals)*10) / 10.0
		return &v, nil
	}

	cpu, err1 := queryP95("CpuUtilization")
	ram, err2 := queryP95("MemoryUtilization")
	if err1 != nil && err2 != nil {
		return nil, nil, err1
	}
	return cpu, ram, nil
}

func percentile95(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := make([]float64, len(vals))
	copy(cp, vals)
	sort.Float64s(cp)
	idx := int(math.Ceil(0.95*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func fetchBudgetsSDK(ctx context.Context, client budget.BudgetClient, tenancy string) ([]protocol.BudgetItem, error) {
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	resp, err := client.ListBudgets(cctx, budget.ListBudgetsRequest{
		CompartmentId:  common.String(tenancy),
		LifecycleState: budget.ListBudgetsLifecycleStateActive,
		TargetType:     budget.ListBudgetsTargetTypeAll,
	})
	if err != nil {
		return nil, err
	}

	res := make([]protocol.BudgetItem, 0, len(resp.Items))
	for _, b := range resp.Items {
		item := protocol.BudgetItem{
			Name:        derefStr(b.DisplayName),
			State:       string(b.LifecycleState),
			ResetPeriod: string(b.ResetPeriod),
		}
		if b.Amount != nil {
			v := float64(*b.Amount)
			item.Amount = &v
		}
		if b.ActualSpend != nil {
			v := float64(*b.ActualSpend)
			item.Actual = &v
		}
		if b.ForecastedSpend != nil {
			v := float64(*b.ForecastedSpend)
			item.Forecast = &v
		}
		if b.AlertRuleCount != nil {
			item.AlertRuleCount = *b.AlertRuleCount
		}
		if b.Id != nil && *b.Id != "" {
			rctx, rcancel := context.WithTimeout(ctx, 15*time.Second)
			rResp, rErr := client.ListAlertRules(rctx, budget.ListAlertRulesRequest{
				BudgetId: b.Id,
			})
			rcancel()
			if rErr == nil {
				for _, r := range rResp.Items {
					if r.LifecycleState != budget.LifecycleStateActive {
						continue
					}
					thr := 0.0
					if r.Threshold != nil {
						thr = float64(*r.Threshold)
					}
					item.AlertRules = append(item.AlertRules, protocol.BudgetAlertRule{
						Name:          derefStr(r.DisplayName),
						Type:          string(r.Type),
						Threshold:     thr,
						ThresholdType: string(r.ThresholdType),
						Recipients:    derefStr(r.Recipients),
						State:         string(r.LifecycleState),
					})
				}
				if len(item.AlertRules) > item.AlertRuleCount {
					item.AlertRuleCount = len(item.AlertRules)
				}
			}
		}
		res = append(res, item)
	}
	return res, nil
}

func upsertBudgetWithClient(ctx context.Context, client budget.BudgetClient, tenancy string, req protocol.RPCUpsertBudgetRequest) (*protocol.BudgetItem, error) {
	cctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	// Find any existing active budget
	listResp, err := client.ListBudgets(cctx, budget.ListBudgetsRequest{
		CompartmentId:  common.String(tenancy),
		LifecycleState: budget.ListBudgetsLifecycleStateActive,
		TargetType:     budget.ListBudgetsTargetTypeAll,
	})
	if err != nil {
		return nil, err
	}

	amt32 := float32(math.Round(req.Amount*100) / 100.0)
	ruleType := budget.AlertTypeActual
	if strings.EqualFold(req.RuleType, "FORECAST") {
		ruleType = budget.AlertTypeForecast
	}

	var budgetID string
	budgetName := strings.TrimSpace(req.Name)
	if budgetName == "" {
		budgetName = DefaultBudgetName
	}

	if len(listResp.Items) > 0 {
		// Prefer matching name or first active budget
		target := listResp.Items[0]
		for _, it := range listResp.Items {
			if it.DisplayName != nil && (*it.DisplayName == budgetName || *it.DisplayName == DefaultBudgetName || *it.DisplayName == "always-free-guard") {
				target = it
				break
			}
		}
		budgetID = derefStr(target.Id)
		budgetName = derefStr(target.DisplayName)
		_, err = client.UpdateBudget(cctx, budget.UpdateBudgetRequest{
			BudgetId: common.String(budgetID),
			UpdateBudgetDetails: budget.UpdateBudgetDetails{
				Amount: &amt32,
			},
		})
		if err != nil {
			return nil, fmt.Errorf("update budget: %w", err)
		}
	} else {
		createResp, err := client.CreateBudget(cctx, budget.CreateBudgetRequest{
			CreateBudgetDetails: budget.CreateBudgetDetails{
				CompartmentId: common.String(tenancy),
				Amount:        &amt32,
				ResetPeriod:   budget.ResetPeriodMonthly,
				TargetType:    budget.TargetTypeCompartment,
				Targets:       []string{tenancy},
				DisplayName:   common.String(budgetName),
				Description:   common.String("OCI-MonitorAnything Always Free & Spend Guard"),
			},
		})
		if err != nil {
			return nil, fmt.Errorf("create budget: %w", err)
		}
		budgetID = derefStr(createResp.Id)
	}

	// Upsert alert rule on that budget
	rulesResp, err := client.ListAlertRules(cctx, budget.ListAlertRulesRequest{
		BudgetId: common.String(budgetID),
	})
	if err != nil {
		return nil, fmt.Errorf("list alert rules: %w", err)
	}

	var activeRule *budget.AlertRuleSummary
	for i := range rulesResp.Items {
		if rulesResp.Items[i].LifecycleState == budget.LifecycleStateActive {
			activeRule = &rulesResp.Items[i]
			break
		}
	}

	msg := fmt.Sprintf("OCI-MonitorAnything Alert: Spend threshold (%.2f) reached — inspect OCI Console immediately.", req.Amount)
	if activeRule != nil {
		_, err = client.UpdateAlertRule(cctx, budget.UpdateAlertRuleRequest{
			BudgetId:    common.String(budgetID),
			AlertRuleId: activeRule.Id,
			UpdateAlertRuleDetails: budget.UpdateAlertRuleDetails{
				Type:          ruleType,
				Threshold:     &amt32,
				ThresholdType: budget.ThresholdTypeAbsolute,
				Recipients:    common.String(req.Email),
				Message:       common.String(msg),
			},
		})
		if err != nil {
			return nil, fmt.Errorf("update alert rule: %w", err)
		}
	} else {
		_, err = client.CreateAlertRule(cctx, budget.CreateAlertRuleRequest{
			BudgetId: common.String(budgetID),
			CreateAlertRuleDetails: budget.CreateAlertRuleDetails{
				DisplayName:   common.String(DefaultAlertRuleName),
				Type:          ruleType,
				Threshold:     &amt32,
				ThresholdType: budget.ThresholdTypeAbsolute,
				Recipients:    common.String(req.Email),
				Message:       common.String(msg),
			},
		})
		if err != nil {
			return nil, fmt.Errorf("create alert rule: %w", err)
		}
	}

	amt64 := float64(amt32)
	return &protocol.BudgetItem{
		Name:           budgetName,
		Amount:         &amt64,
		State:          "ACTIVE",
		ResetPeriod:    "MONTHLY",
		AlertRuleCount: 1,
		AlertRules: []protocol.BudgetAlertRule{
			{
				Name:          DefaultAlertRuleName,
				Type:          string(ruleType),
				Threshold:     amt64,
				ThresholdType: "ABSOLUTE",
				Recipients:    req.Email,
				State:         "ACTIVE",
			},
		},
	}, nil
}

func detectConsoleEmail(ctx context.Context, prov common.ConfigurationProvider, region, tenancy string) string {
	client, err := identity.NewIdentityClientWithConfigurationProvider(prov)
	if err != nil {
		return ""
	}
	if region != "" {
		client.SetRegion(region)
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	resp, err := client.ListUsers(cctx, identity.ListUsersRequest{
		CompartmentId: common.String(tenancy),
	})
	if err != nil {
		return ""
	}
	for _, u := range resp.Items {
		if u.LifecycleState != identity.UserLifecycleStateActive {
			continue
		}
		if u.Email != nil && strings.Contains(*u.Email, "@") {
			return strings.TrimSpace(*u.Email)
		}
		if u.Name != nil && strings.Contains(*u.Name, "@") {
			return strings.TrimSpace(*u.Name)
		}
	}
	return ""
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000.0
}

func fmtCommaInt(v float64) string {
	n := int64(math.Round(v))
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		b.WriteString(s[i : i+3])
		if i+3 < len(s) {
			b.WriteByte(',')
		}
	}
	return b.String()
}
