# Engineering decisions log (made without waiting for the owner)

Owner rule (2026-11-29): when a spec is silent, ambiguous or contradictory, the engineer picks the best option,
records it here, and keeps going. Owner reviews at the end and changes anything needed.
Format: ID | milestone/chunk | question | decision | why | how to change. Status: DECIDED (owner may override).

| ID | Where | Question | Decision | Why | To change |
|---|---|---|---|---|---|
| D-001 | M2-C24 doctor | `MinFreeRuntimeBytes` has no value in any spec | 2 GiB | Run folders, logs and DB backups are small; 2 GiB leaves headroom without false alarms | constant in `internal/doctor/doctor.go` (and runner if it gets one) |
| D-002 | M2-C19 clockcheck | Skew limit: compare exact skew or rounded `SkewS`? | Rounded `SkewS`, strictly greater than limit | Date header has 1 s resolution; exact compare makes the boundary test flaky | `core/clockcheck` Check |
| D-003 | M2-C19 | Caller-supplied HTTP client | Shallow-copy it, force `CheckRedirect`, keep caller timeout | Never mutate caller state; honours spec step 2 | clockcheck/check.go |
| D-004 | M2-C19 tests | CLK-007b used one shared httptest cert so "untrusted primary" was not tested | Test uses a server with its own self-signed cert | httptest TLS servers all share one certificate | clockcheck/check_test.go |
| D-005 | M2-C21 | Milestone row says "key role check + versioning read" but spec 11 says cloud never reads bucket settings | Treat as integration-only (INT-CLD-003/004) + doctor row 22 INFO | Spec 11 s1/s12 and SPK-14 are explicit; objectAdmin key cannot read settings | milestone doc M2.md should be corrected |
| D-006 | Review C7 | smtp_port 465 rejected although spec range is 1..65535 | Keep rejected | Error text says "not 465" on purpose (STARTTLS only, mail spec rejects implicit TLS) | config/validate.go |
| D-007 | M2-C23 decide | retire_folder / extend_final in M2 | Return ErrNotAllowed (exit 1) | FY code (fy.OnRetire/OnExtend) is M4 | wire in M4 |
| D-008 | M2-C23 | PrepareDecision with no COPY_ONLY / BLOCKED row | ErrStale | Nothing to compute cap or write/read choice from | web/decision.go |
| D-009 | M2-C23 | allow_deletes without --fy | Default to current FY | Matches how rows are scoped | cli/cmd_decide.go |
| D-010 | M2-C23 | adopt_target action/seen_marker_id derivation | From newest BLOCKED target row verdict: DST-09/10 write, DST-08 read, others ErrNotAllowed | Mirrors TargetGuard table | runner/decision.go |
| D-011 | M2-C23 | Live CLI wiring builds only the cloud target | Same as app.go until M3 adds NAS | Keeps behaviour consistent | cli/cmd_decide.go |
| D-012 | M2-C16..18 notify | Constants deviated from spec | RetryAfter 30 min, FollowupGrace 2 h, FailureRepeat 12 h (spec 03 s9) | Spec is authoritative; runner.RetryAfter now aliases notify.RetryAfter (layering: runner imports notify) | notify.go |
| D-013 | M2-C16..18 notify | Flush with MAIL-01 auth banner set | One send attempt per Flush; if still failing skip rest of the round | Banner clears only on SENT; old code could never recover | notify.go Flush |
| D-014 | M2-C16..18 | report.tmpl | Not added (reports are M4/M5) | Out of scope | add with reports |
| D-015 | Review F1 | Guards in production | `EnableGuards: true` in app.New | M2 exit gate needs guards live | app/app.go |
| D-016 | Process | Tests and code by different agents | Kept (Haiku A writes tests, Haiku B code). Review-fix tests (F2..F5, C3, N1) were written by the main session | Small, verified fixes; mutation-checked each | n/a |
| D-017 | M2-C24a doctor | Quick mode and clock check | Quick = offline verdict, no network | Spec 19 s6.2 row 19 | doctor |
| D-018 | M2-C24a doctor | Constants TickInterval/HeartbeatStaleKill/WatchdogEvery/WatchdogBootDelay live in packages doctor cannot import | Mirrored in doctor.go with comment naming the source | Import-layer rule | doctor.go |
| D-019 | M2-A4 aam run | Light jobs (maintenance, weekly_report) and the sweep | Foreground, no lock and no sweep (a sweep needs the lock to prove RUNNING rows dead) | Spec 22 s6.2 step 4 vs 07 s6.17 conflict | cli/cmd_run.go |
| D-020 | M2-A4 aam run | `weekly_audit` without --target | CLI usage error (exit 2), per spec 22 | Runner still accepts "" for all targets | cli/cmd_run.go |
| D-021 | M2-A4 aam run | ErrBusy message has no row id | Message omits "(row N)" | runner.ErrBusy carries no id | cli/cmd_run.go |
| D-022 | M2-C24a doctor | user_version newer than binary: spec s6.2 row 5 says FAIL, frozen test DOC-017 says WARN | Follow the test (WARN) for now | Test is the frozen contract; revisit with spec owner | doctor/checks_local.go |
| D-023 | M2-C24a doctor | store.MaxStartedAt missing | Newest started_at taken from ListRuns(Limit 1000) | Approximation is enough for the heartbeat/last-run row | doctor/checks_service.go |
| D-024 | M2-C24a doctor | Rows 20-35 and 37 | Not returned until C24b/M3 add them in s6.2 order | Chunked build | doctor/doctor.go |
| D-025 | M2-C24a doctor | -race cannot run (no cgo here) | Run race detector on the trial box | Environment limit | n/a |
| D-026 | M2-A4 aam run | Enqueue returns zero rows | Print "Nothing was queued ... no pass to run", exit 0 | Spec silent | cli/cmd_run.go |
| D-027 | M2-A4 aam run | ServiceState error | Exit 1, never fall through to foreground | Could run a job while service is up | cli/cmd_run.go |
| D-028 | M2-A4 aam run | `--target nas` | Accepted only when config has [nas]; runner registers the nas target in M3 | NAS leg is M3 | app/app.go (M3) |
| D-029 | M2-A4 aam run | Phase-change progress lines | Not printed; no runner callback | Cosmetic, add later | cli/cmd_run.go |
| D-030 | M2-C24b doctor | CloudProbe/MailProbe method sets | Test-writer's design kept (seam interfaces in doctor/checks_cloud.go, checks_mail.go) | Spec left them open | doctor |
| D-031 | M2-C24b doctor | Bucket settings with objectAdmin key | Production always ErrSettingsDenied -> row SKIPPED "cannot verify with this key" | SPK-14 | cli/doctor_live.go |
| D-032 | M2-C24b doctor | healthcheck_url probe sends HEAD to base ping URL | Kept (spec 19 row 35 allows); risk: may register a success ping. Owner may switch to DNS/TCP-only | Cheap, spec-allowed | notify/healthcheck.go ProbeHealthcheck |
| D-033 | M2-C24b doctor | rclone error text matching (auth/bucket-missing) is heuristic | Accepted; verify against real rclone output on trial box | No real GCS here | cli/doctor_live.go |
| D-034 | M2-C24b doctor | winsys lacks AccountRights, DiskFreeBytes, EventSourceRegistered, DHCPEnabled, OSVersion | Add in follow-up chunk M2-C24c before M2 exit | Otherwise aam doctor FAILs on a real box | winsys |
| D-035 | M2-C24c winsys reads | Tests and code by one agent | Allowed for thin OS wrappers (no logic to test-first) | Process exception | winsys |
| D-036 | M3-C01 config nas | Rules already implemented in M0/M1 | Tests added and pass immediately; no red phase possible | Nothing left to implement | config/nas_m3_test.go |
| D-037 | M3-C01 CFG-208 | NAS password validation lives in secrets, not config | Test it in secrets package in a later chunk (CFG-208 row) | Spec 01 puts CFG-2xx in secrets_test | secrets |
| D-038 | M3-C01 CFG-214 | ID used twice in spec 01 (seed_bwlimit M3 and secrets ACL M1) | Keep both; seed_bwlimit tests named TestCFG214_M3_* | Avoid renumbering the spec | config |
| D-039 | Owner rule 2026-11-29 | Production code must be real and work on Windows Server 2016 through Windows 11 (no faking in production code; fakes only in tests) | All winsys/nas code uses real Win32 APIs available on 2016+ (no APIs newer than Server 2016 / build 14393 without fallback); tests may use fakes or local real resources (this PC, local rclone, fake folders) | Owner instruction | winsys, nas, setup |
| D-040 | M2-C24b winsys live reads | Process exception: tests and code for the winsys reads (AccountRights, DiskFreeBytes, EventSourceRegistered, DHCPEnabled, OSVersion) written by one agent | Thin OS wrappers with no logic to split; the pure parsing parts are unit tested in sysinfo_test.go and the Windows calls are smoke tested in sysinfo_windows_test.go | Owner allowed a single-agent exception for thin wrappers | winsys/sysinfo*.go |
| D-041 | M3-C02 fakewin | Typed per-surface script methods instead of generic Script(surface,...) | Kept | Type-safe, fits spec call names | testsupport/fakewin |
| D-042 | M3-C02 fakewin | Unscripted Ports default OPEN (spec 29 s6.7); DiskFree/ARP unscripted return error | Kept; NAS down-tests script closed ports explicitly | Spec rule; one-line flip if wanted | fakewin |
| D-043 | M3-C02 fakewin | Queue semantics: Ports last value repeats; WNet and Tool results consumed once then default | Follows frozen tests (TSU-061/062, WIN-013) | Tests are the contract | fakewin |
| D-044 | M3-C02 winsys | Setup interface and its WIN-043 assertion | Deferred to the chunk that creates winsys.Fake | Not needed yet | winsys |

| D-045 | M3-C04 | nas.parseUNC rejects empty folder elements (`\nas\b\x`); a DNS lookup returning zero addresses is an error so DestIsLocal fails closed; default LookupIP uses net.DefaultResolver with ctx. NAS-004..008 (VersionsDir, MagicPacket, Prepare wake half) are written by the chunks that own those symbols (C06, C07, C08), not C04. RedactValues() (required by target.Target) goes into connect.go (C05) where the password lives. | Spec s6.1/s6.11 silent; fail-closed is the safe default. |
| D-046 | M3-C03 winsys | SendARP non-zero codes: 67 (ERROR_BAD_NET_NAME) and 1168 (ERROR_NOT_FOUND) wrap `ErrNotFound` and the errno; other codes return the plain errno | Spec 21 s6.13 says "ErrNotFound or the Win32 error" without codes; both-wrapped keeps errors.Is and ErrnoOf working | winsys/arp_windows.go |
| D-047 | M3-C03 winsys | DiskFreeBytes moved from sysinfo_windows.go to disk_windows.go and normalises a bare UNC share (`\h\s` gets a trailing `\`, WIN-035) | Spec 21 s6.13 and WIN-035; behaviour for local paths unchanged | winsys/disk*.go |
| D-048 | M3-C03 winsys | WNet add treats ERROR_ALREADY_ASSIGNED (85) as success, as spec 21 s6.10 says; 1219 is still returned | Spec explicit; with no local name the code is rarely seen | winsys/wnet.go |
| D-049 | M3-C03 winsys | A Win32 WNet call cannot be cancelled; the Windows WNet test runs it in a goroutine with a 60 s limit and fails instead of hanging | Spec WIN-test rule "never hangs" | winsys/netwin_test.go |
| D-050 | M3-C03 winsys | errNotWindows message generalised to "only available on Windows" (it now covers WNet and ARP stubs too) | Same sentinel for all non-Windows stubs | winsys/fakes_other.go |

| D-051 | M3-C03 | Test and code for M3-C03 were written by one Haiku agent (tests first, red before green). Same rationale as D-035: thin Win32 wrappers whose behaviour is fixed by the OS, verified against the real OS here (WNet err 67, SendARP gateway MAC, UNC disk free). | Process exception, owner may review. |

| D-052 | M3-C08 | M3.md row for C08 says NAS-029..034 but spec 12_nas.md s13 assigns 029..034 to Finish/ShutdownArgs/verify/WNet cancel (C09) and the purge rows are NAS-036..042. Followed the spec: C08 covers NAS-004,005,036..042; C09 covers NAS-029..034. Versions helpers are free functions (VersionsRoot, VersionsDir, ParseStamp, PurgeVersions); SMB gets thin wrappers later. PurgeVersions takes no ctx. Purge ages by IST civil days. | Spec is the authority over the milestone index. |

| D-053 | M3-C05/C06 | Tests placed by content, not by M3 table (connect 019..022; wake 006..018). Proposed constants (spec silent): WakePoll 5 s, StabilityWait 10 s, port-445 dial timeout 5 s. Bad WoL MAC at wake time maps to AAM-NAS-02 (non-retryable). Password is registered for redaction as soon as it is read (before WNet add). Integration tests INT-NAS-001/002/006 are env-gated (AAM_INT_NAS_*), skipped here; need the NAS/VM. SO_BROADCAST on Windows UDP unverified here, INT-NAS-006 will confirm. | Fail-safe defaults; owner may retune constants. |

| D-054 | M3-C07/C09 | nas defines its own FinishInput/FinishResult (spec 12 s3 richer fields) because core/target's carry only OK/Skipped. Reconciling core/target (and the SMB->target.Target assertion) is done in C12..C18 when the runner NAS pass and app wiring land. Skipped Finish returns a nil error; error only when attempted and not verified. Proposed constants: shutdown command limit 120 s, closed probes 2, fail-nights-before-mail 3, woken-flag max age 36 h. Deps.RunTool defaults to winsys.RunSystemTool; Finish refuses when RunTool is nil. Marker probe helpers (MarkerInfo/ParseMarker/NewMarkerJSON) have no NAS test row: deferred to C12/C14 where the runner needs them. NAS-045/046 (NoWake) already pass via wake.go. | Smallest change; core/target is shared with the cloud path. |

| D-055 | M3-C10 | The smb branches of rclone argv builders (rows 2,3,4,5,8,9,11) were already implemented in M1/M2; C10 therefore had no red phase. NAS-variant exact-slice tests added (RCL-003,005,008,011,014,015,020) as regression pins; no code chunk needed. The versions dir is supplied by the caller in TransferArgs.BackupDir. Real SMB case-rename behaviour (--ignore-case-sync, SPK-03) remains a live-box check. | Tests-only chunk; documented. |

| D-056 | M3-C16 | Tick already handles the NAS leg (budget 4h/first-upload 10h, first-sight floor); TCK-025 and TCK-031 tests are regression pins, no code chunk. Open: spec s6.4 says HasAnyRow(job,target) for first-sight but code uses newest scheduled row only (differs only when a non-scheduled row exists with no scheduled row); kept code behaviour. Complement case (first-upload flag set AND a good run => normal budget) not yet tested. | Owner may rule on HasAnyRow wording. |

| D-057 | M3-C11 | Real bug found by the C11 tests: runner passes the target kind "gcs" to verify.DailyPrecheck, which special-cased only "cloud", so the cloud leg wrongly took the NAS copied-count shortcut (skip or CHK-02 when copied=0). Fixed: only "nas"/"smb" use the shortcut; every other kind runs the check. RCL-066/069 and VER-019 spec rows were already green (smb phrase table and precheck existed). | Fail toward running the check. |
| D-058 | M3-C17 | NTF-046/051 already satisfied; tests are regression pins. Open for owner: RUN-07 first-upload-done INFO is not idempotent per spec 14 s6.1 step 0 (a sweep re-offer of the same good run could mail twice; relies on state flipping once). PARTIAL first-upload writes Event Log 201 but sends no mail; kept. | Flagged only. |
