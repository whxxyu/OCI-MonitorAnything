# Oracle Cloud (OCI) Instance Principal IAM Setup

`OCI-MonitorAnything` uses **OCI Instance Principal** (`IMDSv2`) via the native Go OCI SDK (`github.com/oracle/oci-go-sdk/v65`).
You **never** need to generate, download, or store OCI API keys (`~/.oci/config` or `.pem` private keys) on your server.

Setup takes **2 minutes** in the Oracle Cloud Console and only needs to be done **once per OCI tenancy**.

---

## Step 1: Create a Dynamic Group

> [!IMPORTANT]
> Stay inside your tenancy's built-in **`Default`** Identity Domain — do **not** create a separate Identity Domain.

1. Open **OCI Console** → **Identity & Security** → **Domains** → **Default** (or **Dynamic Groups** in legacy tenancies) → **Dynamic Groups** → **Create Dynamic Group**.
2. Set the name to (click the copy icon on the right):
   ```text
   oci-monitor-anything-nodes
   ```
3. Add a **Matching Rule** (choose one option):

   **Option A — Scope to an entire compartment / root tenancy (Simplest for 1 or more servers in the tenancy):**
   ```text
   ANY {instance.compartment.id = 'ocid1.tenancy.oc1..<your-tenancy-or-compartment-ocid>'}
   ```

   **Option B — Scope to specific instance(s) (Strictest least-privilege):**
   ```text
   ANY {instance.id = 'ocid1.instance.oc1.<region>.<your-instance-id>'}
   ```
   *(For multiple instances in the same tenancy, list them comma-separated inside `ANY { ... }`.)*

> [!TIP]
> Open the **FinOps** tab in `OCI-MonitorAnything` Web UI and click **🔑 IAM** on any server card — it automatically detects both your `compartment.id` and `instance.id` via IMDSv2 with **1-click Copy** buttons for the Dynamic Group name, Matching Rule, Policy name, and all 7 statements!
> You can also print your exact OCIDs from the CLI with `oci-ma-agent --check-oci`.

---

## Step 2: Create the IAM Policy (Root Compartment)

1. Go to **Identity & Security** → **Policies** → make sure your **Root Compartment** is selected → click **Create Policy**.
2. Set the name to:
   ```text
   oci-monitor-anything-policy
   ```
3. Toggle **Show manual editor** and paste these 7 statements:

```text
Allow dynamic-group oci-monitor-anything-nodes to read usage-reports in tenancy
Allow dynamic-group oci-monitor-anything-nodes to manage usage-budgets in tenancy
Allow dynamic-group oci-monitor-anything-nodes to read metrics in tenancy
Allow dynamic-group oci-monitor-anything-nodes to read instance-family in tenancy
Allow dynamic-group oci-monitor-anything-nodes to read volume-family in tenancy
Allow dynamic-group oci-monitor-anything-nodes to read users in tenancy
Allow dynamic-group oci-monitor-anything-nodes to read limits in tenancy
```

### What each statement enables

| Statement | Purpose |
|---|---|
| `read usage-reports` | 30-day daily billing history, MTD spend, yesterday's spend, and monthly A1 OCPU-hours / GB-hours burn rate. |
| `manage usage-budgets` | Reads active budgets & alert rules, automatically creates the `$0.01` Always Free budget guard (`oci-monitor-anything-free-guard`), and allows editing budget limits from Web UI / Telegram / CLI. |
| `read metrics` | Reads 7-day p95 CPU/RAM Idle Guardrail (20% reclaim threshold) and Monthly Egress MTD (`oci_vcn`). |
| `read instance-family` | Counts active Ampere A1 OCPU & RAM allocations across the tenancy. |
| `read volume-family` | Sums Boot & Block Volume storage against the 200 GB Always Free limit. |
| `read users` | Auto-detects your OCI Console owner email so `$0.01` budget alerts work out-of-the-box without setting `BUDGET_EMAIL`. |
| `read limits` | Authoritatively detects **Free Tier** (`2 OCPU / 12 GB` · `1,500 OCPU-h / 9,000 GB-h`) vs **PAYG** (`4 OCPU / 24 GB` · `3,000 OCPU-h / 18,000 GB-h`) directly from OCI Compute service limits (`standard-a1-core-count`). *(Optional — if omitted, the agent automatically infers tier from A1 capacity & regions, and you can also override per server in Web UI or via `OCI_ACCOUNT_TYPE=free\|payg`.)* |

### Optional: Strict Read-Only Mode (No Auto-Budget Creation)

If you prefer not to grant budget write access, replace `manage usage-budgets` with `read usage-budgets`, omit `read users`, and set `AUTO_SETUP_BUDGET=0` in `/etc/oci-monitor-anything/agent.env`.

---

## Step 3: Verify with CLI Preflight

Run on your OCI server right after saving the policy (OCI IAM propagation typically takes 10–30 seconds):

```bash
# Native install:
oci-ma-agent --check-oci

# Docker install:
docker exec oci-monitor-anything-agent oci-ma-agent --check-oci
```

Expected output (all 8 checks `[PASS]`):
```text
OCI-MonitorAnything Preflight Check (node=oci-node-1)
------------------------------------------------------------
[PASS] OCI IMDSv2 Metadata                      region=us-ashburn-1 shape=VM.Standard.A1.Flex (4 OCPU / 24 GB)
[PASS] Instance Principal Auth                  provider initialized
[PASS] Tenancy OCID                             ocid1.tenancy.oc1..a...xyz123
[PASS] OCI Usage API (read usage-reports)       MTD=USD 0.00, Yesterday=USD 0.00
[PASS] OCI Monitoring API (read metrics)        Egress MTD=12.40 GB
[PASS] OCI Budgets API (usage-budgets)          1 active budget(s)
[PASS] OCI IAM Email Detection (read users)     owner@example.com
[PASS] OCI Account Tier (Free Tier vs PAYG)     PAYG (4 OCPU / 24 GB · 3000 OCPU-h / 18000 GB-h) [limits-api] (OCI A1 limit=80 OCPU)
```

---

## Managing the `$0.01` Always Free Budget Guard

When `AUTO_SETUP_BUDGET=1` (default), the agent idempotently verifies whether any active OCI budget already exists:
- If an active budget already exists, it **never duplicates or overwrites it**.
- If none exists, it creates **`oci-monitor-anything-free-guard`** (`0.01` monthly) with email alert rule **`oci-monitor-anything-spend-alert`** (`ACTUAL >= 0.01`) sent to `BUDGET_EMAIL` (or your auto-detected OCI Console email).

You can adjust the budget limit or recipient email anytime via:
- **Web UI:** **FinOps** → **Edit Budget** button
- **Telegram Bot:** `/budget <node> <amount> [email]`
- **CLI:** `oci-ma-agent --setup-budget --amount 1.00 --email ops@example.com`
