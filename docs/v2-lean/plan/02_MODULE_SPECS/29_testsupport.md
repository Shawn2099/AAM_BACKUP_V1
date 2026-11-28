# 29 internal/testsupport - fakerclone, fake clock, SMTP sink, temp environment, goldens, fakewin (test-only helpers)

Status: spec rev 1, 2026-11-28 (Sonnet draft for Opus review). Binding references: `00` s4, s5 (roles, frozen-test rule), `01` s2 (layer `test`),
s4 (file list), `03` s16 (fakerclone script format), s17 (spikes), s13 (argv catalogue), `05` s1, s3, s4, s7, `ERRATA`. Layer `test`: imported only from
`_test.go` files and `testseams` builds (01 s2; check PTH-005). Test prefix `TSU`.

**Safety rule (00 s5.6, 05 s3):** no helper here ever sends a real WoL packet, real shutdown, real GCS call or contacts a real SMTP server. The
loopback-NAS allowance exists only behind `-tags testseams`. `fakewin` shutdown records an argv and returns a scripted result; it cannot power off the PC.

---

## s1 Purpose and scope

Provides the deterministic building blocks every other spec's component and E2E tests name (FR, FC, SS, FW, tempenv, goldens):

| Helper | Package | Used as |
|---|---|---|
| fake rclone program + script format | `testsupport/fakerclone` (`main.go`, `script.go`) + `testsupport/fakerclone.go` | FR |
| controllable clock | `testsupport/fakeclock` | FC |
| in-process SMTP server | `testsupport/smtpsink` | SS |
| temp Root, config, DB, secrets | `testsupport/tempenv` | all component tests |
| golden loader | `testsupport/goldens` | RPT, FLT, RCL, setup XML |
| scriptable Windows fakes (SCM, WNet, ports, ARP, shutdown, account, ACL, firewall, task) | `testsupport/fakewin` | FW |
| fixtures | `testdata/rclone/v1.76.0/`, `testdata/config/`, `testdata/setup/` | RCL, CFG, SET |

Not in scope: production code, the real `rclone.exe`, the VM harness, mutation scripts (run by hand per 05 s6), network tests.

**Build tags.** Default (no tag): helpers compile, but anything that would reach into production seams does not. `-tags testseams`: production
code compiles the seams (`AAM_FAKE_NOW`, `AAM_TOOL_RCLONE`, the loopback-NAS allowance); fakerclone is built and selected through them.
`-tags integration`: real Windows, VM only. A seam never exists in a release build (SET/INS check: release binary contains no `AAM_FAKE_NOW`
string, TSU-070).

---

## s2 Files (01 s4)

| File | Content |
|---|---|
| `fakerclone/main.go` | the fake `rclone.exe` program (scripted) |
| `fakerclone/script.go` | `Script`, `Rule`, `Load`, matching (shared by the program and by tests) |
| `fakerclone.go` | `Build(t) string` (once per `TestMain`), `Script` helpers, `Calls(path)` reader |
| `fakeclock/clock.go` | `Clock`: `Now`, `Set`, `Advance`, `Sleep`, `After` |
| `smtpsink/sink.go` | `Sink`: `Start`, `Addr`, `Mails`, `FailNext`, `Close` |
| `tempenv/env.go` | `New(t, opts) *Env` |
| `goldens/goldens.go` | `Read(t, rel)`, `Compare(t, rel, got)` |
| `fakewin/fakewin.go` (+ `scm.go`, `net.go`, `acct.go`) | scriptable fakes |
| `*_test.go` | TSU-* |

---

## s3 Public API

```go
// fakerclone (03 s16 format; this spec owns the file format implementation, 03 owns the field list)
type Rule struct {
    Cmd          string   `json:"cmd"`
    ArgsContain  []string `json:"args_contain"`
    Times        int      `json:"times"`      // 0 = unlimited
    Exit         int      `json:"exit"`
    Stdout       string   `json:"stdout"`
    Stderr       string   `json:"stderr"`
    Log          []map[string]any `json:"log"`        // JSON lines written to --log-file
    Stats        *StatsSpec `json:"stats"`            // {every_ms, count, bytes_step}
    SleepMS      int      `json:"sleep_ms"`
    Hang         bool     `json:"hang"`
    WriteFiles   []FileSpec `json:"write_files"`
    DeleteFiles  []string `json:"delete_files"`
    Golden       string   `json:"golden"`
}
type Script struct{ Rules []Rule `json:"rules"` }
func Build(t testing.TB) string                          // path to fakerclone.exe (go build once per test binary; cached by hash of sources)
func (s Script) Write(t testing.TB, dir string) string   // returns script path
func Env(t testing.TB, exe, script, calls string) []string // AAM_TOOL_RCLONE, AAM_FAKERCLONE_SCRIPT, AAM_FAKERCLONE_CALLS
func Calls(t testing.TB, path string) []Call             // Call{Argv []string; EnvNames []string}

// fakeclock
type Clock struct{ /* mutex, now, timers */ }
func New(start time.Time) *Clock
func (c *Clock) Now() time.Time
func (c *Clock) Set(t time.Time)                         // forward or back (clock-jump tests)
func (c *Clock) Advance(d time.Duration)                 // fires timers/Sleepers due
func (c *Clock) Sleep(ctx context.Context, d time.Duration) error  // blocks until Advance passes d or ctx done (never real time)
func (c *Clock) Pending() int                            // sleepers waiting (lets a test sync)

// smtpsink
type Mail struct{ From string; To []string; Data []byte; Subject, Body string; TLS bool; AuthUser string; At time.Time }
func Start(t testing.TB, o Options) *Sink                // 127.0.0.1:0; Options{RequireAuth, AuthUser, AuthPass, STARTTLS bool, Cert}
func (s *Sink) Addr() (host string, port int)
func (s *Sink) Mails() []Mail
func (s *Sink) FailNext(n int, code int, text string)    // reply `code text` to the next n mails (4xx transient / 5xx permanent / 535 auth)
func (s *Sink) Wait(d time.Duration, n int) bool         // real-time bounded wait for n mails (loopback only)

// tempenv
type Options struct{ Config string /* testdata/config name or inline TOML */; NoDB bool; Secrets map[string]string; Now time.Time; Mode string /* fy|whole_drive */ }
type Env struct{ Paths paths.Paths; Config *config.Config; DB *store.DB; Secrets *secrets.Store; Clock *fakeclock.Clock; SourceDir, NASDir string }
func New(t testing.TB, o Options) *Env                   // t.TempDir() Root, Bin; file-backed secrets (test cipher, not DPAPI, see s6.5)
func (e *Env) WriteSource(rel, content string, mtime time.Time)

// goldens
func Read(t testing.TB, rel string) []byte               // under testdata/
func Compare(t testing.TB, rel string, got []byte)       // exact match; `-update` flag refused when CI=1 (os.Getenv("CI"))

// fakewin (FW)
type FW struct{ /* records every call: Calls() []Call{Name, Args, At} */ }
func New(t testing.TB, clock *fakeclock.Clock) *FW
// scriptable surfaces: SCM (services map, ChangeRequest channel, StartPending checkpoints), WNet (Add/Cancel scripts by code, 1219),
// Ports (host:445 open/closed sequences), ARP (ip -> mac), Shutdown (exit codes), Accounts (users, rights), ACLs (path -> spec),
// Firewall, Tasks, EventLog (id, type, msg captured), Elevated bool, DiskFree (path -> bytes), Hostnames/IPs, LookupIP.
func (f *FW) Script(surface string, steps ...Step)
func (f *FW) Calls(surface string) []Call
```

### s3.1 Required from other modules

| Module (spec) | Needed | Used for |
|---|---|---|
| rclone (10) | the real argv builders, so fakerclone's `args_contain` matches production argv; `Tool` honouring `AAM_TOOL_RCLONE` under `testseams` | FR |
| paths (28) | `paths.Paths` constructor from a root dir | tempenv |
| config (01) | `Load`, `Validate`, `Save`; testdata names | tempenv |
| store (02) | `Open(CreateIfMissing)`, `Migrate` | tempenv |
| secrets (01) | `Store` constructor accepting a cipher interface (`Protect(b)/Unprotect(b)`); test cipher in testsupport (reversible, not secure) | tempenv |
| winsys (21) | interface types `Setup`, `WNet`, `Ports`, SCM adapter types for `fakewin` to implement | FW |
| runlog / applog (25) | log redaction helper checks used by tests | helpers |
| core/sched, runner | the clock seam (`Now func() time.Time`) | FC |
| `docs/plan 03` s16 | field list of the script format | FR |

---

## s4 Data owned

Only test artefacts: `testdata/**` (goldens, fixtures), `t.TempDir()` folders, the call-log file written by fakerclone. Nothing outside the test temp
folder is ever written. No secrets, real passwords, keys or client data in any fixture or golden (public repo, 05 s4).

---

## s5 States and transitions

fakerclone invocation: `start -> match rule -> (sleep | hang | emit) -> apply file effects -> exit`. A `Times` counter is kept in a state file next to the
script (`<script>.state`) so separate processes share it. `Hang` ends only when the process is killed (tests the Job Object / tree kill).

---

## s6 Algorithms

### s6.1 fakerclone program
1. Read `AAM_FAKERCLONE_SCRIPT` (JSON). Missing env/file -> exit 99 and stderr `fakerclone: no script`.
2. Append one JSON line to `AAM_FAKERCLONE_CALLS` first: `{"argv":[...],"env":["RCLONE_CONFIG_AAM_GCS_..."]}` - env **names only** matching
   `RCLONE_`, never values (so tests can assert credentials travel via env without storing them).
3. **Version call:** `argv[1] == "version"` with no matching rule -> stdout `rclone v1.76.0\n- os/version: ...` exit 0 (03 s13 row 1 default, so
   most tests need no rule).
4. Find the first rule (in order) whose `cmd` equals `argv[1]`, whose `args_contain` strings are all present as whole argv elements (substring
   match is allowed only for elements wrapped in `~` in the script, e.g. `~--max-delete=`), and whose `Times` is not exhausted. **No rule matches ->
   exit 98 and stderr `fakerclone: unexpected argv: <argv>`** and the call is marked unexpected in the call log. A component test fails on any
   unexpected call (`Calls` helper asserts none by default). This pins the catalogue argv of 03 s13 (05 s4).
5. Effects in this order: `sleep_ms` (real sleep, bounded <= 5 s by a hard cap) -> `log` lines to the `--log-file` path (or `golden` file's lines)
   -> `stats` lines every `every_ms` x `count` with growing `bytes` by `bytes_step` (JSON `--use-json-log` shape of the golden) -> `write_files` /
   `delete_files` under the destination argument (only when it is a local path inside the test temp dir; a path outside `os.TempDir()` -> exit 97
   refusing) -> `stdout`, `stderr` -> `hang` (sleep forever) -> exit with `exit`.
6. Crash mid-output: `Rule.Truncate` (PROPOSED-ADD, N bytes) cuts the last log line to N bytes and exits non-zero without a final stats line;
   simulates SPK-05. Truncated JSON lines: a `log` element given as a JSON string (not an object) is written raw, so a half line can be scripted.
7. The program never touches the network and never reads real rclone config.

### s6.2 Script helpers
`Script.Write` marshals deterministically (stable key order). `Env` returns the three env entries; production side reads `AAM_TOOL_RCLONE` only under
`testseams`. Convenience builders (PROPOSED-ADD): `Ok(cmd, golden)`, `FailExit(cmd, code, stderr)`, `Hang(cmd)`, `Locked(cmd)` (log with the
`LockedTexts` and exit 1), `TimeLimit(cmd)` (exit 10).

### s6.3 fakeclock
Single mutex. `Now()` returns the set time (no real time passes). `Set` moves forward or back; timers/sleepers whose due time <= new now are woken
on `Advance` only (not on `Set`; a test calls `Advance(0)` to flush after `Set`). `Sleep` registers a waiter and blocks on a channel; ctx done
returns `ctx.Err()`. Never uses `time.Sleep`/`time.After` of the real clock. `Pending()` lets a test wait until the code under test is blocked
before advancing (deterministic hand-off). Time zone: `Zone` IST from embedded tzdata (01 s2) so tests do not depend on the machine zone.

### s6.4 smtpsink
Built on `net.Listen("tcp","127.0.0.1:0")`; minimal SMTP: EHLO (advertises `STARTTLS` and `AUTH PLAIN LOGIN` per options), STARTTLS with a
per-test self-signed ECDSA cert, AUTH, MAIL/RCPT/DATA/QUIT, RSET. Records each mail with parsed `Subject` and a decoded text body. `FailNext(n,
code, text)` replies the scripted code to the next n `DATA` ends (or to AUTH for 535) so MAIL/NTF rows can test transient (4xx), permanent (5xx),
auth failure and connection drop (`code 0` = close the socket). Binds loopback only; refuses any non-loopback client.

### s6.5 tempenv
Creates `Root` and `Bin` under `t.TempDir()`, writes the chosen config (`testdata/config/<name>.toml` or inline TOML, with `source.path` and
`nas.path` rewritten to temp folders), opens and migrates a DB, builds a `secrets.Store` with the **test cipher** (identity + magic prefix; DPAPI is
not available on Linux CI and not needed), sets `Clock` to `Options.Now` (default `2026-11-27T01:00:00+05:30`). `Cleanup` closes the DB. Always
sets the environment through `t.Setenv` (never process-global leaks). NAS dir = a local folder acting as the UNC share; with `-tags testseams` the
loopback-NAS allowance lets `nas.New` accept it.

### s6.6 goldens
`Compare` normalises line endings only when the golden name ends `.txt` (rule stated per golden file). `-update` flag: refused with `t.Fatal`
when `CI=1` or when `-update` is combined with `-count>1`; otherwise rewrites the file and fails the test with "golden updated: review the diff"
(so an update cannot pass silently). A changed golden needs an Opus-approved reason in the commit (05 s4).

### s6.7 fakewin
One struct per surface, each with a script queue per call key (e.g. `WNet.Add("\\nas01\b")` -> `[ok]`, `[1219, ok]`). Unscripted calls on a surface use
a documented default (success) except `Shutdown`, whose default is **exit 5 (refused)**, so an unscripted shutdown can never "succeed". `Ports`
sequences are consumed per dial. `SCM` models StartPending/Running/Stopped with checkpoints and records `ChangeRequest`s. `Accounts` models users,
rights and passwords (a password is stored hashed with SHA-256 so tests can assert "unchanged / reset" without holding plaintext in asserts).
`Calls(surface)` returns the ordered call record with the fake-clock time. A `Strict` mode fails the test on a call to a surface that was not
scripted (used by E2E-179: not elevated must make no mutating call).

---

## s7 External commands and system calls

None except in fakerclone (`os` file writes in the test temp dir, process exit). `Build` runs `go build` (exec of the Go toolchain) once per test
binary into the module build cache; it fails clearly when `go` is missing. No network.

---

## s8 Config keys and constants used

None of the production keys are read. Env: `AAM_TOOL_RCLONE`, `AAM_FAKERCLONE_SCRIPT`, `AAM_FAKERCLONE_CALLS`, `AAM_FAKE_NOW` (read by production under
`testseams`; this module sets it through `t.Setenv`), `CI` (golden update guard). PROPOSED-ADD: `FakercloneSleepCap` = 5 s.

---

## s9 Logging and events

None produced. fakerclone writes its call log (s6.1 step 2). Test failures print the unexpected argv in full.

---

## s10 Failure behaviour

| Situation | Behaviour |
|---|---|
| `go build` of fakerclone fails | `Build` calls `t.Fatal` with the build output; every dependent test fails (never skips, 05 s7 rule 1) |
| script missing/invalid | fakerclone exit 99; test fails |
| unexpected argv | exit 98; call log marks it; `Calls` helper fails the test |
| two tests share a call log | forbidden by `Env` (one temp dir per test) |
| clock `Sleep` never advanced | test times out via `go test -timeout`; `Pending()` aids debugging |
| smtpsink port clash | uses port 0 |
| golden missing | `t.Fatal` with the path (not an auto-create without `-update`) |
| helper imported from production package | check PTH-005 fails the layer-import test |

---

## s11 Security notes

No real secret anywhere; the test cipher is deliberately not DPAPI and refuses to run when `GOOS` release build tag `!testseams` pulls it in
(compile guard). fakerclone logs env names only. fakewin never executes anything. smtpsink binds loopback only. Fixtures are committed to a public
repo: a lint test (TSU-072) scans `testdata/**` for patterns of private keys (`-----BEGIN`), `AIza...`, `smtp` app-password-like 16-letter strings and
real mail domains other than `example.test`.

---

## s12 Must NOT be in this module

| Thing | Owner |
|---|---|
| any production decision logic (classifier, guards) | production packages (helpers only replay scripted output) |
| the VM / trial-box harness and mutation scripts | `tools/`, 05 s6 |
| real rclone golden recording | `tools/record-goldens.ps1` (the module only loads them) |
| real Windows calls | `winsys` (`integration` tag) |
| test assertions of other modules' behaviour | the owning spec's tests |

---

## s13 Tests

| ID | Layer | Scenario | Inputs | Expected | M |
|---|---|---|---|---|---|
| TSU-001 | component | fakerclone matches rule | script rule `cmd=size, args_contain=[--json]`, run `size --json x` | stdout/exit per rule; call log has 1 line | M0 |
| TSU-002 | component | argv mismatch | run `size x` (missing `--json`) | exit 98, stderr has `unexpected argv`; `Calls` flags unexpected | M0 |
| TSU-003 | component | rule order and `times` | two rules same cmd, first `times=1` | 1st call rule 1, 2nd call rule 2; state file shared across 2 processes | M0 |
| TSU-004 | component | version default | `version` with no rule | stdout first line `rclone v1.76.0`, exit 0 | M0 |
| TSU-005 | component | log + stats emission | rule with `log` (2 lines) and `stats {every_ms:10,count:3,bytes_step:100}` | `--log-file` has 2 + 3 JSON lines; bytes 100,200,300 | M0 |
| TSU-006 | component | golden playback | `golden=sync_ok.jsonl` | log file lines equal the golden | M0 |
| TSU-007 | component | write/delete files | `write_files` + `delete_files` on a local dest | files appear/disappear; dest outside temp -> exit 97 | M0 |
| TSU-008 | component | hang and kill | `hang=true`; parent kills tree | process gone; no orphan | M0 |
| TSU-009 | component | crash mid-output | `Truncate=40` | last line is 40 bytes, no stats line, exit non-zero | M0 |
| TSU-010 | component | env names only | env `RCLONE_CONFIG_AAM_GCS_SERVICE_ACCOUNT_CREDENTIALS=secret` | call log has the name, never `secret` | M0 |
| TSU-011 | component | no script | env missing | exit 99 | M0 |
| TSU-012 | unit | args_contain `~` substring | `~--max-delete=` vs `--max-delete=100` | matches; plain element needs exact | M0 |
| TSU-013 | component | sleep cap | `sleep_ms=60000` | process sleeps at most `FakercloneSleepCap` | M0 |
| TSU-020 | unit | fakeclock now/advance | start T, Advance 90 s | Now = T+90 s | M0 |
| TSU-021 | unit | Sleep wakes on Advance | goroutine Sleep(10 s); Advance(9 s) -> still blocked; Advance(1 s) | wakes | M0 |
| TSU-022 | unit | Sleep ctx cancel | cancel ctx | returns ctx.Err; waiter removed (`Pending`=0) | M0 |
| TSU-023 | unit | clock jump back / forward | Set(T-1h), Set(T+25h) | Now follows; no waiter fires on back-jump | M0 |
| TSU-024 | unit | concurrent safety | 50 goroutines Sleep/Advance under `-race` | no race, all wake | M1 |
| TSU-025 | unit | zone | `Now()` formatted | IST offset +05:30 regardless of machine TZ | M0 |
| TSU-030 | component | smtpsink receives | send a mail via `net/smtp` | `Mails()` 1; subject, body, from, to parsed | M1 |
| TSU-031 | component | auth + STARTTLS | RequireAuth, STARTTLS | mail `TLS=true`, `AuthUser` set; wrong password -> 535 | M1 |
| TSU-032 | component | FailNext 4xx / 5xx / drop | n=1 each | client sees 451 / 550 / EOF; next mail accepted | M1 |
| TSU-033 | component | loopback only | connect from a non-loopback address (fake) | refused | M1 |
| TSU-034 | component | many mails order | 5 mails | `Mails()` in arrival order | M1 |
| TSU-040 | component | tempenv builds | default | Root/Bin exist; DB at newest migration; config validates; secrets readable; Clock set | M0 |
| TSU-041 | component | tempenv modes | `Mode=whole_drive` | config `source.mode` whole_drive; NAS path has folder below share | M0 |
| TSU-042 | component | tempenv isolation | two envs in one test | distinct Roots; no global env leak after cleanup | M0 |
| TSU-043 | component | no real config | | `config.CONFIG_PATH` equivalents point inside temp; real `C:\ProgramData\AAM` untouched | M0 |
| TSU-044 | unit | WriteSource | content + mtime | file with exact mtime | M0 |
| TSU-050 | unit | goldens compare | equal / different | pass / fail with diff text | M0 |
| TSU-051 | unit | `-update` refused in CI | `CI=1 -update` | fatal | M0 |
| TSU-052 | unit | update never silent | `-update` locally | file rewritten and test fails "review the diff" | M0 |
| TSU-053 | unit | missing golden | | fatal, not created | M0 |
| TSU-060 | component | fakewin WNet script | `[1219, ok]` | first Add 1219, second ok; Calls ordered | M3 |
| TSU-061 | component | fakewin shutdown default | no script | exit 5 (refused) | M3 |
| TSU-062 | component | fakewin ports sequence | `[closed, closed, open]` | dials return that order; then last value repeats | M3 |
| TSU-063 | component | fakewin SCM | start/stop with checkpoints | states StartPending -> Running; Stop request recorded | M1 |
| TSU-064 | component | fakewin accounts | create, reset password | stored hash changes; plaintext absent from `Calls` | M1 |
| TSU-065 | component | fakewin strict mode | unscripted call | test fails | M1 |
| TSU-066 | component | fakewin elevation | `Elevated=false` | `IsElevated` false | M1 |
| TSU-070 | unit | seams absent in release | release build string scan (no `testseams`) | no `AAM_FAKE_NOW`, `AAM_TOOL_RCLONE`, loopback allowance in the binary | M1 |
| TSU-071 | unit | helper import guard | scan production packages | no import of `testsupport` (PTH-005 cross-check) | M0 |
| TSU-072 | unit | fixture secret lint | `testdata/**` | no key material / real domains / app-password patterns | M0 |
| TSU-073 | unit | golden inventory | `testdata/rclone/v1.76.0/` | every golden referenced by an RCL/CLD/VER row; every referenced file exists; synthetic ones have `synthetic_` in the name (05 s4) | M0 |
| TSU-074 | component | fakerclone against production argv | run `rclone.Tool` argv for each 03 s13 row 1-15 against the matching rule | no exit 98 for any catalogue row | M1 |

---

## s14 Mutation-check targets

1. fakerclone returning success on unmatched argv (exit 98 removed) - TSU-002 must fail; this keeps the argv catalogue pinned.
2. `Times` exhaustion ignored (TSU-003).
3. fakeclock firing sleepers on `Set` backwards (TSU-023).
4. fakewin shutdown default success (TSU-061).
5. golden `-update` allowed in CI (TSU-051).

---

## s15 UNVERIFIED items and open questions

| Item | Note |
|---|---|
| goldens for check `-`/`!` symbols, size/lsjson on missing prefix, final stats on kill | recorded in M0 spikes SPK-05, SPK-06, SPK-07, SPK-09; fixtures added when spikes land |
| fakerclone real-time `sleep_ms` slows tests | cap 5 s; prefer `fakeclock` + `Hang` for long behaviour |
| `go build` of fakerclone on CI Linux must produce a Windows-path-free binary | fakerclone avoids OS-specific code; on Linux CI the exe has no `.exe` suffix: `Build` returns the right name |

Open questions (for Opus):
- Q1: should smtpsink also model Gmail-specific replies (535-5.7.8 text, SPK-16)? Proposed: yes as a named preset `GmailBadPassword`.
- Q2: does the E2E package path (05 s3: "fixed by the M1 chunk that creates testsupport") live under `internal/app` or top-level `e2e/`?

PROPOSED-ADD catalogue gaps: `Rule.Truncate`; script convenience builders (`Ok`, `FailExit`, `Hang`, `Locked`, `TimeLimit`); fakerclone default `version`
reply; `FakercloneSleepCap`; `~substring` marker in `args_contain`; fakerclone exit codes 97/98/99; `fakewin` Strict mode and the shutdown default
exit 5; test cipher for `secrets`; `testdata/setup/` folder; `synthetic_` filename rule for hand-written goldens (already in 05 s4, folder naming
here); the exact script field `Truncate` and `args_contain` marker to be added to 03 s16.
