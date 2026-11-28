# 11 internal/cloud - the "cloud" target (one Google Cloud Storage bucket through rclone's named remote `aam_gcs`)

Status: spec rev 1, 2026-11-27 (Opus). Binding references: `00`, `01` s4, `03` s6, s8, s10.5, s13.1-13.3, s17, s18.5.
Layer L2. Test prefix `CLD`.

---

## s1 Purpose and scope

Implements `core/target.Target` for target name `cloud`, kind `gcs`:
- `Root`, `Remote(p)` per 03 s13.1 (`aam_gcs:<bucket>[/<prefix>]`, `/<fy>` per pass).
- `Env()` per 03 s13.3 (named remote `aam_gcs` configured only through env; no config file; F31).
- `Prepare`: load `gcs_key_json` from secrets, validate it, build the env. Missing or invalid key = `AAM-CLD-04`;
  secrets file unreadable = `AAM-SYS-14`. No network call.
- `FreeBytes` = -1 (unknown; G3/free-space rule s18.6 step 8 is NAS only). `Finish` = no-op.
- `DestIsLocal` = false (a bucket is never this machine).

GCS facts baked in:
- Transfers pass `--gcs-no-check-bucket` (03 s13.2 rows 6/7) because the key has `roles/storage.objectAdmin`
  on this bucket only and cannot read or create bucket metadata (F21, SPK-12). See 10 s15 Q1 for row 14.
- Bucket **versioning, soft-delete and lifecycle are bucket settings**, set by the person who creates the bucket.
  The objectAdmin key cannot change them, and (R3 G) it also cannot READ them (`buckets.get` needs a role the key
  lacks). So `doctor` does not call any bucket-settings API: its row 22 is INFO "cannot verify with this key; check
  versioning/soft-delete/lifecycle in the Cloud Console" (spec 19). There is no `cloud.BucketSettings` function.
  This package never reads or changes bucket settings.
- **Noncurrent-version restore is not possible through rclone** (GO_SPIKE_RESULTS: the GCS backend lists live
  objects only). A deleted or overwritten file is restored from a noncurrent version through the Google Cloud
  Console. The M2 runbook `docs/runbooks/gcs-noncurrent-restore.md` (01 s4) documents it, proven on the test
  prefix (SPK-13). No code in v2 restores noncurrent versions (no `cloud.google.com/go/storage` dependency;
  09 lists no such library).
- GCS is case-sensitive: no `--ignore-case-sync` on cloud commands (F03 is NAS only; R3 A: the sync flag is `--ignore-case-sync`, `--ignore-case` is a filter flag).

H-events touched: H12 (restore, runbook only). Findings: F17 (missing prefix = 0 is decided by the runner),
F21, F31.

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `gcs.go` | `type GCS`, `New`, `Name`, `Kind`, `Root`, `Remote`, `Env`, `Prepare`, `FreeBytes`, `DestIsLocal`, `Finish` |
| `env.go` | `buildEnv(keyJSON)`, `validateKey(raw)` (pure) |
| `gcs_test.go` | CLD-* |

---

## s3 Public API

```go
type GCS struct { /* unexported: bucket, prefix, mode, secrets, log, env (after Prepare) */ }

type Options struct {
    Bucket     string        // cloud.bucket (03 s8.1)
    Prefix     string        // cloud.prefix ("" allowed)
    SourceMode string        // source.mode: "fy" | "whole_drive"
    Secrets    SecretGetter  // reads gcs_key_json
    Log        *slog.Logger
}
type SecretGetter interface{ Get(name string) (string, error) } // satisfied by secrets.Store

func New(o Options) *GCS                         // called by app (01 s6)

func (g *GCS) Name() string                      // "cloud"
func (g *GCS) Kind() string                      // "gcs" (= rclone.KindGCS)
func (g *GCS) Root() string                      // "aam_gcs:" + bucket + ("/" + prefix if prefix != "")
func (g *GCS) Remote(p target.Pass) string       // Root() + "/" + p.FY when p.FY != ""; Root() when p.FY == "" (whole_drive)
func (g *GCS) Env() []string                     // nil before a successful Prepare; else the 3 entries of s6.3
func (g *GCS) Prepare(ctx context.Context, log *slog.Logger, o target.PrepareOptions) error // nil or *target.FaultError; o.NoWake ignored (R3 G, same signature as nas)
func (g *GCS) FreeBytes(ctx context.Context) (int64, error)               // (-1, nil)
func (g *GCS) DestIsLocal(ctx context.Context, root string) (bool, error) // (false, nil) (R3 ER-14)
func (g *GCS) Finish(ctx context.Context, in target.FinishInput) (target.FinishResult, error) // {Skipped:"not_applicable"}, nil
func (g *GCS) RedactValues() []string            // the key JSON (compacted) after Prepare, for rclone.Request.Redact
```

Callers: `core/runner` (prepare, measure, pass, finish), `core/audit`, `restore`, `doctor` (Prepare + probe).

### s3.1 Required from other modules

| Module (file) | Needed | Used for |
|---|---|---|
| `core/target` (`target.go`) | `Target` interface with the methods above (incl. `DestIsLocal`, `Finish(ctx, FinishInput) (FinishResult, error)`); `Pass{FY string; Order int}`; `FaultError{Code string; Retryable bool; Detail string; Err error}` implementing `error`; `FinishInput`, `FinishResult` (field lists in 12 s3) | all methods |
| `secrets` (`secrets.go`) | `Store.Get("gcs_key_json") (string, error)`; sentinel `secrets.ErrUnreadable` for an unreadable/undecryptable file (03 s10.5) | Prepare |
| `core/faults` | code constants `AAM-CLD-04`, `AAM-SYS-14`; `Retryable(code)` | Prepare errors |
| `applog` | logger | Prepare logs |
(`Kind()` returns `"gcs"` directly without importing `rclone`, keeping L2->L2 imports disallowed per `01` s2.)

Note: the architecture's `Prepare(ctx, r *Run)` and `Finish(ctx, o *Occurrence) error` are replaced by the
signatures above (internal API, not frozen); the reviewer reconciles with spec 07 and the `core/target` file.

---

## s4 Data owned

- Owns nothing persistent. Holds the env (with the key) in memory only, inside the `GCS` value.
- Reads: secret `gcs_key_json` (03 s10.5) on every `Prepare`. Config values arrive through `Options`.
- Never writes the key to disk, argv, logs or the DB (03 s13.3, 03 s11.2).

---

## s5 States and transitions

| State | Event | Next |
|---|---|---|
| unprepared (`env == nil`) | Prepare ok | prepared |
| unprepared | Prepare fails | unprepared (env stays nil) |
| prepared | Prepare ok (key re-read) | prepared (env replaced; key rotation takes effect) |
| prepared | Prepare fails | unprepared (env set to nil, so no command runs with a stale key) |

`GCS` methods are safe for use from one goroutine at a time (the heavy worker). `Env` and `Prepare` are
guarded by a mutex so a doctor call from the web/CLI graph cannot race (cheap).

---

## s6 Algorithms

### s6.1 Root (pure)
`"aam_gcs:" + Bucket`, plus `"/" + Prefix` when `Prefix != ""`. Bucket and prefix are validated by `config`
(03 s8.1: no leading/trailing `/`, no `..`, no `\`). The remote name `aam_gcs` maps to env prefix
`RCLONE_CONFIG_AAM_GCS_` (rclone upper-cases the remote name).

### s6.2 Remote (pure)
`p.FY != ""` -> `Root() + "/" + p.FY`; else `Root()`. `SourceMode` is used only to assert the pairing: in
`whole_drive` mode a non-empty `p.FY` is a programming error -> Remote returns `Root()` and logs ERROR
(the runner never builds such a pass). In `fy` mode an empty `p.FY` likewise logs ERROR and returns `Root()`.

### s6.3 Prepare (I/O: secrets read only)
1. `raw, err := Secrets.Get("gcs_key_json")`.
   - `errors.Is(err, secrets.ErrUnreadable)` -> env = nil; return `FaultError{Code:"AAM-SYS-14", Retryable:false}`.
   - any other err -> same as unreadable (fail closed), Detail = err text.
2. `raw` empty after `strings.TrimSpace` -> env = nil; `FaultError{Code:"AAM-CLD-04", Detail:"no cloud key stored"}`.
3. `validateKey(raw)` (pure): must be a JSON object; `type == "service_account"`; `client_email` non-empty and
   contains `@`; `private_key` non-empty and contains `-----BEGIN` (PEM). Any failure -> env = nil;
   `FaultError{Code:"AAM-CLD-04", Detail:<which field>}` (never the value).
4. `compact` = `json.Compact(raw)` (removes newlines between fields; escapes inside strings stay).
5. env = exactly, in this order:
   - `RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage`
   - `RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS=<compact>`
   - `RCLONE_CONFIG_AAM_GCS_BUCKET_POLICY_ONLY=true`
   (03 s13.3; names and the need for bucket_policy_only are SPK-08.)
6. Log INFO event `phase` with `step=prepare`, `target=cloud`, `client_email` domain part only (after `@`).
7. Return nil.

Prepare is idempotent and does no network I/O; reachability, auth and bucket problems surface in the
`probe` step through the transport classifier (10 s6.11: CLD-01/02/03/05/06/07).
The runner's connectivity retry (`ConnectRetries`) does not apply to cloud Prepare (it cannot fail
transiently).

### s6.4 FreeBytes, DestIsLocal, Finish
Constant results (s3). `Finish` returns `FinishResult{Skipped:"not_applicable"}`; it never touches settings.

---

## s7 External commands and system calls

None run by this package. The rclone commands that use `Root`/`Remote`/`Env` are 03 s13.2 rows 2-7, 10, 12,
14, 15 (built in `rclone`, run by the runner). Env is passed as `rclone.Request.Env`; the rclone Tool drops
inherited `RCLONE_*` variables first (10 s6.4).

---

## s8 Config keys and constants used

| Key / constant | Use |
|---|---|
| `cloud.bucket` | Root |
| `cloud.prefix` | Root |
| `source.mode` | Remote assertion |
| `cloud.schedule`, `cloud.max_hours`, `cloud.bwlimit` | not read here (runner/sched) |
| `MarkerName` | not used here; the marker path is built only by `rclone.MarkerPath(KindGCS, root)` (R3 ER-05; `/` separator) |

---

## s9 Logging and events

| Event | Level | When | Fields |
|---|---|---|---|
| `phase` | INFO | Prepare ok | `target=cloud`, `step=prepare`, `sa_domain` |
| `phase` | ERROR | Prepare fault | `target=cloud`, `code` (CLD-04 / SYS-14), `detail` (field name only) |

No Event Log writes, no notifications (the runner raises them from the FAILED row).

---

## s10 Failure behaviour

| Situation | Behaviour | Status / fault |
|---|---|---|
| crash / power loss | nothing persistent here | - |
| clock jump | not used | - |
| runtime disk full | not used | - |
| network / DNS / TLS inspection | seen in `probe` (transport classifier) | FAILED AAM-CLD-01/02, retry row |
| key revoked / wrong project | seen in `probe` | FAILED AAM-CLD-03 (no retry) |
| key missing / malformed | Prepare | FAILED AAM-CLD-04 (no retry) |
| key lacks permission on bucket | probe or transfer | FAILED AAM-CLD-05 |
| bucket deleted / misspelled | probe | FAILED AAM-CLD-06 |
| billing / quota | probe or transfer | FAILED AAM-CLD-07 |
| missing prefix (first night, new FY) | probe/size exit 3 or empty (SPK-07) | runner rule F17: count 0 with a verified marker |
| rclone hang | rclone Tool limits | AAM-TOOL-02 |
| DB locked | not used | - |
| config invalid | `New` is never called (app refuses to start, 03 s8) | AAM-SYS-12 path |
| secrets unreadable | Prepare | FAILED AAM-SYS-14 |

---

## s11 Security notes

- The key lives only in process memory and in the child env block. `commands.jsonl` stores env **names**;
  `RedactValues` feeds `rclone.Request.Redact` as defence in depth.
- Logs never contain the key, `private_key`, or the full `client_email` (domain only).
- Least privilege: `roles/storage.objectAdmin` on this bucket only (architecture s12). It cannot delete the
  bucket or change versioning, lifecycle or soft-delete. It **can** delete or overwrite live objects; the
  noncurrent versions then protect them for the lifecycle period (accepted risk "GCS lifecycle keeps about
  2 versions").
  (R3, accepted-risk note, role unchanged) `objectAdmin` also includes `storage.objects.delete`, which can delete
  noncurrent (versioned) generations by generation number. A compromised key or a bug could therefore destroy the
  version history, not only live objects. The owner accepted `objectAdmin`; nothing in v2 deletes noncurrent
  generations, and the role is NOT changed by this pass.
- No config file is written; whether rclone reads one at all is SPK-08 (10 s15 Q3).

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| rclone argv text, running rclone | `rclone` |
| missing-prefix = 0 rule, marker rules, guards | `core/runner`, `core/guard` |
| bucket settings checks (versioning, soft-delete, lifecycle, role): not possible with this key; `doctor` row 22 is INFO only (R3 G) | `doctor` |
| noncurrent restore | runbook (SPK-13); `restore` restores live objects only |
| mail, incidents, statuses | `notify`, `core/runner` |

---

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| CLD-001 | unit | Name/Kind | | `cloud` / `gcs` | M0 |
| CLD-002 | unit | Root no prefix | bucket `aam-firm` | `aam_gcs:aam-firm` | M0 |
| CLD-003 | unit | Root with prefix | prefix `a/b` | `aam_gcs:aam-firm/a/b` | M0 |
| CLD-004 | unit | Remote fy | Pass{FY:`FY26-27`} | `aam_gcs:aam-firm/a/b/FY26-27` | M0 |
| CLD-005 | unit | Remote whole_drive | Pass{FY:""} | Root | M0 |
| CLD-006 | unit | Remote mismatch | fy mode + FY ""; whole_drive + FY set | Root + ERROR log | M0 |
| CLD-007 | unit | Env before Prepare | | nil | M0 |
| CLD-008 | unit | Prepare ok | valid synthetic key (generated test key, never a real one) with newlines | nil; Env = 3 entries in s6.3 order; credentials value = compact JSON (no `\n` between fields) | M0 |
| CLD-009 | unit | key empty / spaces | | CLD-04, Retryable false; Env nil | M0 |
| CLD-010 | unit | key not JSON / JSON array | | CLD-04 | M0 |
| CLD-011 | unit | wrong type / missing client_email / email without `@` / missing private_key / key not PEM | 5 subtests | CLD-04, Detail names the field, never the value | M0 |
| CLD-012 | unit | secrets unreadable | Get returns ErrUnreadable / other error | SYS-14 | M0 |
| CLD-013 | unit | Prepare failure after success | ok, then key removed | second Prepare CLD-04, Env nil | M0 |
| CLD-014 | unit | key rotation | ok key A, then key B | Env has B | M0 |
| CLD-015 | unit | FreeBytes / DestIsLocal / Finish | | -1,nil / false,nil / Skipped not_applicable | M0 |
| CLD-016 | unit | no secret in logs | capture slog during Prepare ok and fail | no `private_key` content, no full email | M0 |
| CLD-017 | unit | RedactValues | after Prepare | contains the compact key | M0 |
| CLD-018 | component | env through Tool | fakerclone probe with `Env()`; parent has `RCLONE_CONFIG_AAM_GCS_TYPE=evil` | call log env names: the 3 names once each; argv has `aam_gcs:` root | M0 |
| INT-CLD-001 | integration (trial box, test prefix) | named remote via env, no config file | real key, `lsjson` root | exit 0; rclone log has no config-file read (SPK-08) | M0 |
| INT-CLD-002 | integration (trial box) | missing prefix | `lsjson`/`size` on `aam-v2-test/none` | record exit 0-empty or 3 (SPK-07); runner rule fixture updated | M0 |
| INT-CLD-003 | integration (trial box) | objectAdmin key + no-check-bucket | transfer row 6 and marker write row 14 with and without the flag | with flag ok; record failure without (SPK-12) | M2 |
| INT-CLD-004 | integration (trial box) | bucket 404, bad key goldens | | record goldens for 10 s13.3 | M2 |
| INT-CLD-005 | acceptance (trial box, manual) | noncurrent restore proof | upload, overwrite, delete a test object under the test prefix; restore an older generation in Cloud Console per the runbook | file content equals the older version; runbook steps verified and written (SPK-13) | M2 |

---

## s14 Mutation-check targets

1. Root: `prefix != ""` condition (empty prefix must not give a trailing `/`).
2. Env order and exact names (a typo in a name must fail CLD-008).
3. Prepare failure sets env to nil (mutation keeping the old env must fail CLD-013).
4. validateKey: each field check (removing one must fail its CLD-011 subtest).
5. ErrUnreadable maps to SYS-14 not CLD-04.

---

## s15 UNVERIFIED items and open questions

| Item | Spike |
|---|---|
| env names, `bucket_policy_only` need, no config read | SPK-08 |
| missing-prefix behaviour of lsjson/size | SPK-07 |
| `--gcs-no-check-bucket` needed with objectAdmin; row 14 needs it too | SPK-12 (10 s15 Q1) |
| doctor can read versioning/soft-delete with objectAdmin | SPK-14: expected NO (R3 G; doctor row 22 is INFO "check in Console"); keep SPK-14 to record the actual API error |
| noncurrent restore path | SPK-13 |

Open question: should `Prepare` also check that the key's `project_id` field exists? Not required by 03 s10.5;
left out.
