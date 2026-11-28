continue till the end

# 04 internal/core/faults - the fault catalogue (03 s6) with its full user-facing text, and rendering

## s1 Purpose and scope

Holds, as Go data, every fault code of 03 s6 with the plain-English text a non-technical accounting firm reads in
mails, on the dashboard and in reports: title, "What happened", "Is my data at risk?", 1-2 "What to do" steps,
who acts. Provides `Lookup` and `Render`. It does not decide which code a run gets (rclone classifier, runner,
guard, watchdog do that) and it does not send anything (notify).

Implements: 03 s6 (all rows), the 4-part mail body of 03 s7.1, H9 ("fault code and 1-2 steps"), owner rule
"plain English". Tone and content are ported from v1 `core/faults.py` where the meaning is the same (v1 code in
brackets after each title).

Layer L0, stdlib only (`strings`, `sort`, `strconv`, `fmt`).

## s2 Files

- `internal/core/faults/catalog.go` - the catalogue of s6.4 as one Go slice literal of `Fault` values (L0)
- `internal/core/faults/faults.go` - Lookup, All, Render, Retryable, FatalTransport, Who/Kind types, value formatters (L0)
- `internal/core/faults/codes.go` - one string constant per code (R3 F, L0)
- `internal/core/faults/faults_test.go` - FLT-*

## s3 Public API

```go
type Kind string      // "ACTION" | "WARNING" | "INFO" | "NONE"  (NONE = banner/report line only, no mail)
type Who  string      // "you" | "it" | "support" | "nobody"

type Fault struct {
    Code     string    // "AAM-SRC-01"
    Title    string    // fixed text, no placeholders (mail subject tail, dashboard heading)
    Kind     Kind
    Critical bool      // subject [AAM CRITICAL] (03 s6 critical set)
    Status   string    // the 03 s6 "Status" column text, informational
    Retry    string    // "yes" | "no" | "if transport" | "after_crash row" | "-"
    Class    string    // 03 s7.3 class, "" for "-"
    Who      []Who     // in order: who acts first
    What     string    // template
    Risk     string    // template
    Steps    []string  // 1 or 2 templates
    Vars     []string  // placeholder names used in What/Risk/Steps (checked by test FLT-004)
    Retired  bool      // kept forever, never raised again (s6.3)
}
type Rendered struct {
    Code, Title, What, Risk string
    Steps   []string
    Who     []string   // display words, s6.2
    Missing []string   // variable names that were absent or empty and got their fallback (sorted)
}

const UnknownCode = "AAM-SYS-13"

// (R3 F, ADDED-R3) retry and fatal-class helpers; rclone (10) classifier tests and runner use them, no caller re-derives the Retry column.
func Retryable(code string) bool                    // true iff Lookup(code).Retry == "yes" ("if transport", "after_crash row", "-", "no" and unknown codes -> false)
func FatalTransport(code string) bool               // true for CLD-03, CLD-04, CLD-05, CLD-06, CLD-07, NAS-03, DST-11 (10 s6.10 rows 10 and 11a; such a fault is never PARTIAL and never retried)

// Code constants (R3 F, ADDED-R3): one exported string constant per catalogue entry, named "Code" + the code without the dashes
// and "AAM" (AAM-SRC-01 -> CodeSRC01, AAM-CLD-03 -> CodeCLD03, AAM-NAS-03 -> CodeNAS03, AAM-DST-11 -> CodeDST11, AAM-TOOL-04 -> CodeTOOL04, AAM-SYS-13 -> CodeSYS13).
// Callers (rclone, runner, guard, nas, cloud, watchdog, ...) use the constants, never a literal string. Test FLT-021 proves
// that the constants and the catalogue are the same set (no code without a constant, no constant without an entry).
// (R3 D: a fatal probe/transport class reports ITS OWN code (CodeCLD03/05/06/07, CodeNAS03, CodeDST11); only an unclassifiable probe failure falls back to the generic AAM-DST-12.)

func Lookup(code string) (Fault, bool)              // unknown -> (catalogue entry of UnknownCode, false)
func All() []Fault                                  // sorted by Code
func Render(code string, vars map[string]string) Rendered
func TargetPhrase(target string) string             // "cloud" -> "online backup (Google Cloud)", "nas" -> "office NAS backup", else "backup"
func FormatBytes(n int64) string                    // binary units, one decimal: "0 B", "512 B", "1.0 KiB", "12.3 GiB"
func FormatCount(n int64) string                    // thousands separator ",": "1,234"
func FormatDate(t time.Time) string                 // IST date "30 Apr 2027" (t converted with the IST location)
func FormatDateTime(t time.Time) string             // "26 Nov 2026 18:05" IST
```

Callers: notify (compose.go: Render for every mail and the dashboard banner), web (run detail, decisions page,
banner), report (fault titles in rows, RPT-01 line), watchdog fallback mail (Render), cli `status` and `doctor`
(Title). runner, rclone, guard, watchdog, maint only use the **code strings** and `Lookup(code)` to validate a code
in tests.

### s3.1 Required from other modules

| Function                           | Module         | Use                                                                                    |
| ---------------------------------- | -------------- | -------------------------------------------------------------------------------------- |
| `buildinfo.IST() *time.Location` | buildinfo (28) | IST for FormatDate/FormatDateTime (R3 F: the one name; `Location()` does not exist). |

## s4 Data owned

The catalogue (in-binary data). No tables, settings or files.

## s5 States and transitions

None.

## s6 Algorithms (pure)

### s6.1 Lookup / All

1. `Lookup(code)`: exact, case-sensitive match against the catalogue. Found -> (entry, true), also for a retired
   entry. Not found (including `""`) -> (entry of `AAM-SYS-13`, false).
2. `All()` returns a copy sorted by Code (string order).

### s6.2 Render(code, vars)

1. `f, _ := Lookup(code)`. The rendered `Code` is `f.Code` (so an unknown code renders as AAM-SYS-13; notify logs
   the original code).
2. Normalise vars: for every key in the variable table (s6.5) take `vars[key]`; trim spaces; replace control
   characters other than `\n` with a space; `\n` is kept only for `top_folders`; truncate to 500 runes and append
   `...` when longer.
3. Special case `target`: the value given is the target **name** (`cloud`, `nas`); it is replaced by
   `TargetPhrase(name)`. An empty or other value uses the fallback.
4. For each template (What, Risk, each Step): replace every `{name}` with the normalised value, or with the
   fallback from s6.5 when the value is absent or empty (then add `name` to Missing once). A `{name}` whose name
   is not in s6.5 is replaced by `""` and added to Missing (a test, FLT-004, guarantees no catalogue text has
   one). Text outside braces is copied unchanged. There is no escaping syntax; templates contain no other braces.
5. Title is copied unchanged (titles have no placeholders).
6. Who words: you -> `You`, it -> `Your IT person`, support -> `Support (AAM)`, nobody -> `Nobody: it fixes itself`.
7. Render never fails and never panics. The caller (notify) logs `Missing` at WARN (event `mail`, field `missing`).

HTML escaping is NOT done here (the notify/web templates use `html/template`).

### s6.3 Retired codes

- A code is never deleted or reused with a new meaning (03 s2 item 6). To retire one, set `Retired: true`, keep
  every text. Render and Lookup still work so old DB rows display.
- At release v2.0 the retired list is **empty**. No v1 data or codes are carried over: v2 starts a fresh DB, and the v1 -> v2
  renames are in `08_TRACEABILITY.md` s4. Note for support: v1 and v2 codes with the same number can mean
  different things (example: v1 `AAM-NAS-07` = "target on this server", v2 `AAM-NAS-07` = "network or share
  error on the NAS"); the dashboard always shows the title next to the code.

### s6.4 The catalogue

Format per entry: **code - title** [v1 code it ports from]; K = kind, C = critical, S = status, R = retry,
Cl = class, W = who; then What / Risk / Steps. Variables in braces are defined in s6.5. Phrases used across
entries:

- `NEXT` = "Nothing else is needed if the next backup works; you get a mail only if it fails again."
- `FWD` = "Forward this email to support."

#### Source folder

**AAM-SRC-01 - Source folder not found** [v1 SRC-01]. K ACTION, S FAILED, R no, Cl run_failed, W you, support.

- What: "The backup could not find {source} on the server, so the {target} did not run for {fy}."
- Risk: "Your backup copy is safe and unchanged: nothing was copied or deleted. Work saved after {last_good} is not protected until this is fixed."
- Steps: 1 "Check on the server that {source} opens in File Explorer. If a drive is disconnected, reconnect it; if the folder was renamed or moved, put it back." 2 "Then press Run now on the dashboard or wait for tonight's backup. If you cannot find the folder, forward this email to support."

**AAM-SRC-02 - Source folder cannot be read** [v1 SRC-02]. K ACTION, S FAILED, R no, Cl run_failed, W support, it.

- What: "The backup program is not allowed to open {source}. Someone may have changed the folder's permissions."
- Risk: "Your backup copy is safe and unchanged: nothing was copied or deleted. Work saved after {last_good} is not protected until this is fixed."
- Steps: 1 "FWD Support checks that the backup account can still read the folder." 2 "Do not change the folder's permissions yourself."

**AAM-SRC-03 - Source looks empty but the backup has files** [v1 SRC-03]. K ACTION, S BLOCKED g1, R no, Cl blocked (G1), W you.

- What: "{source} has no files, but the {target} still holds {count} files of {fy}. We stopped the backup so an empty or unplugged folder cannot wipe your backup copy."
- Risk: "No. Nothing was deleted from the backup. Your files of {fy} are still in the {target}."
- Steps: 1 "Check on the server whether your files are in {source}. If a drive is missing or the files were moved by mistake, put them back; the next backup then continues by itself." 2 "Only if this folder was emptied or moved on purpose: open the dashboard and click \"Retire this folder (keep the backup)\". If unsure, call support."

**AAM-SRC-04 - Financial-year folder could not be created** [new]. K ACTION, S FAILED, R no, Cl run_failed, W it, support.

- What: "The backup tried to create the folder {fy} inside {source} for the new financial year, but Windows refused."
- Risk: "Your existing backups are safe. Files for {fy} cannot be saved in the expected folder and are not backed up until the folder exists."
- Steps: 1 "Create the folder {fy} inside {source} by hand (right-click, New, Folder)." 2 "If that also fails, forward this email to support."

#### Backup target (both legs)

**AAM-DST-07 - Backup target is this server** [v1 NAS-07]. K ACTION, S BLOCKED target, R no, Cl blocked (TARGET), W support.

- What: "The backup location {dest} points back to this server, not to a separate NAS or the cloud. A copy on the same machine does not protect you, so we stopped."
- Risk: "Nothing was copied or deleted. But until this is fixed you have no separate copy from this backup."
- Steps: 1 "Do not click anything on the dashboard for this message." 2 "FWD The backup location setting is wrong and must be corrected."

**AAM-DST-08 - Backup target is a different disk or bucket** [v1 NAS-08]. K ACTION, S BLOCKED target, R no, Cl blocked (TARGET), W you, support.

- What: "{dest} carries a different backup marker than the one this server uses. It may be another NAS, another disk, or a different cloud bucket. We stopped so your files are not written to the wrong place."
- Risk: "Nothing was copied or deleted. Your last good backup ({last_good}) is wherever the original backup location is."
- Steps: 1 "If you or support replaced the NAS, disk or bucket on purpose: open the dashboard and click \"Use this as the backup target\"." 2 "If not, or if unsure: do not click; call support."

**AAM-DST-09 - New empty backup target** [v1 NAS-09]. K ACTION, S BLOCKED target, R no, Cl blocked (TARGET), W you.

- What: "{dest} is empty, but this server has backed up to a different location before. This is normal after a new NAS, disk or bucket was set up; it is a problem if the location was changed by mistake."
- Risk: "Nothing was copied or deleted. Your older backup copy is still at the previous location."
- Steps: 1 "If this new location is expected: open the dashboard and click \"Use this as the backup target\". The first full copy then starts by itself and can take several nights." 2 "If you did not expect a new location: do not click; call support."

**AAM-DST-10 - Backup target has files but no backup marker** [v1 NAS-10]. K ACTION, S BLOCKED target, R no, Cl blocked (TARGET), W support.

- What: "{dest} already holds files but not the backup's marker file. It may be a different disk or folder. We stopped so we do not overwrite or delete anything in it."
- Risk: "Nothing was copied or deleted, there or anywhere else."
- Steps: 1 "Do not click \"Use this as the backup target\" unless support tells you to." 2 "FWD"

**AAM-DST-11 - NAS is full** [v1 NAS-04]. K ACTION, S FAILED, R no, Cl run_failed, W you, it.

- What: "The NAS has {free} free, but tonight's backup of {fy} needs about {needed}. We did not start, so the NAS does not fill up completely."
- Risk: "Your existing backup on the NAS is safe. Changes made after {last_good} are not yet on the NAS."
- Steps: 1 "Free space on the NAS or add a disk. Do not delete the backup's own folders (the FY folders and _versions); old versions in _versions are removed automatically after their keep period." 2 "Then press Run now on the dashboard. Call support if unsure what to delete."

**AAM-DST-12 - Backup target could not be checked** [v1 CLD-10]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "Before copying, the backup checks that {dest} is the right place and counts what is already there. That check failed, so nothing was copied."
- Risk: "Nothing was copied or deleted. Changes made after {last_good} are not yet in the {target}."
- Steps: 1 "NEXT" 2 "If you get this mail, FWD"

**AAM-DST-13 - Backup marker file is unreadable** [new]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "The backup's marker file (.AAM_TARGET_MOUNTED) at {dest} is damaged, so we cannot prove this is the right backup location."
- Risk: "Nothing was copied or deleted. Changes made after {last_good} are not yet in the {target}."
- Steps: 1 "Do not delete or edit the marker file." 2 "FWD"

#### NAS

**AAM-NAS-01 - NAS not reachable** [v1 NAS-01]. K ACTION, S FAILED, R yes, Cl run_failed, W you.

- What: "The office NAS ({nas_host}) did not answer on the network, so the office NAS backup of {fy} did not run."
- Risk: "Your existing NAS backup is safe. Changes made after {last_good} are not yet on the NAS. The online backup is not affected."
- Steps: 1 "Check that the NAS is switched on and its network cable is plugged in." 2 "Then press Run now on the dashboard. If it fails again, forward this email to support."

**AAM-NAS-02 - NAS did not wake up** [v1 NAS-02]. K ACTION, S FAILED, R yes, Cl run_failed, W you, support.

- What: "We sent the wake-up signal to the NAS ({nas_host}), but it did not start within 15 minutes."
- Risk: "Your existing NAS backup is safe. Changes made after {last_good} are not yet on the NAS."
- Steps: 1 "Switch the NAS on by hand and press Run now on the dashboard." 2 "Tell support: the automatic wake-up needs checking."

**AAM-NAS-03 - NAS refused the login** [v1 NAS-03]. K ACTION, S FAILED, R no, Cl run_failed, W it, support.

- What: "The NAS refused the backup's user name or password, or that user may no longer write to {dest}. This usually happens after a NAS password was changed."
- Risk: "Your existing NAS backup is safe. Nothing new reaches the NAS until the login works."
- Steps: 1 "If the NAS password was changed, enter the new one on the dashboard Settings page (NAS password)." 2 "Otherwise forward this email to support."

**AAM-NAS-04 - NAS connection conflict (error 1219)** [new]. K ACTION, S FAILED, R no, Cl run_failed, W it, support.

- What: "Windows already holds a connection to the NAS under a different user name, and would not open a second one for the backup."
- Risk: "Your existing NAS backup is safe. Nothing new reaches the NAS until this is fixed."
- Steps: 1 "Restart the server if possible; this clears old connections." 2 "If it happens again, forward this email to support."

**AAM-NAS-05 - NAS free space could not be measured** [v1 NAS-05]. K ACTION, S FAILED, R yes, Cl run_failed, W support.

- What: "We could not measure the free space on the NAS, so we did not start (a full NAS could stop the backup half-way)."
- Risk: "Your existing NAS backup is safe. Changes made after {last_good} are not yet on the NAS."
- Steps: 1 "NEXT" 2 "If you get this mail, FWD"

**AAM-NAS-06 - NAS was not confirmed switched off** [v1 NAS-06]. K WARNING, S (finish), R no, Cl shutdown, W you.

- What: "The backups finished, but the NAS ({nas_host}) did not confirm it switched off. This has happened {count} nights in a row."
- Risk: "No. Your backup is fine. The NAS only uses power while it stays on."
- Steps: 1 "Check the NAS and switch it off by hand if it is still on." 2 "Tell support if this keeps happening."

**AAM-NAS-07 - Network or share error on the NAS** [v1 LAN-01]. K ACTION, S FAILED, R yes, Cl run_failed, W you, support.

- What: "The connection to the NAS share dropped or failed during the office NAS backup of {fy}."
- Risk: "Your existing NAS backup is safe; nothing is deleted after an error. Changes made after {last_good} may not be on the NAS yet."
- Steps: 1 "Check the NAS and its network cable." 2 "NEXT If it fails again, forward this email to support."

#### Cloud

**AAM-CLD-01 - Cannot reach Google Cloud** [v1 CLD-01]. K ACTION, S FAILED, R yes, Cl run_failed, W you, it.

- What: "The server could not connect to Google Cloud (no internet, a name lookup problem or a firewall), so the online backup of {fy} did not run."
- Risk: "Your existing online backup is safe. Changes made after {last_good} are not yet in the cloud. The NAS backup is not affected."
- Steps: 1 "Check that the server has internet (open a web page on it)." 2 "Then press Run now on the dashboard. If it fails again, forward this email to support."

**AAM-CLD-02 - Secure connection to Google blocked (firewall/antivirus)** [v1 CLD-02]. K ACTION, S FAILED, R yes, Cl run_failed, W it.

- What: "Your firewall or antivirus (for example HTTPS or web protection) is inspecting the secure connection to Google, so Google rejects it."
- Risk: "Your existing online backup is safe. Changes made after {last_good} are not yet in the cloud."
- Steps: 1 "Your IT person must exclude storage.googleapis.com and oauth2.googleapis.com from HTTPS inspection for this server." 2 "Then press Run now on the dashboard."

**AAM-CLD-03 - Google Cloud refused the login** [v1 CLD-03]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "Google refused the backup's cloud key (it may have expired, been deleted, or lost its permissions)."
- Risk: "Your existing online backup is safe. Nothing new reaches the cloud until a valid key is installed."
- Steps: 1 "FWD The cloud key must be renewed." 2 "Do not create or delete anything in the Google Cloud Console yourself."

**AAM-CLD-04 - Cloud key missing or invalid** [v1 CLD-04]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "The cloud key stored on this server is missing or is not a valid Google service-account key."
- Risk: "Your existing online backup is safe. Nothing new reaches the cloud until a valid key is installed."
- Steps: 1 "FWD Support installs the key again on the Settings page or with aam set-secret gcs_key_json."

**AAM-CLD-05 - Not allowed to save in the bucket** [v1 CLD-05]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "Google accepted the login, but did not allow saving files in {dest}."
- Risk: "Your existing online backup is safe. Nothing new reaches the cloud until the permission is restored."
- Steps: 1 "FWD The key needs the Storage Object Admin role on this bucket."

**AAM-CLD-06 - Bucket not found** [new]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "The cloud bucket in {dest} does not exist, or the key cannot see it."
- Risk: "If the bucket was deleted, the online copy may be gone; your files on this server and on the NAS are not affected. Nothing new reaches the cloud."
- Steps: 1 "FWD now. Do not create a new bucket yourself."

**AAM-CLD-07 - Google Cloud account or quota problem** [new]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "Google stopped the upload because of the cloud account (for example billing, a quota or a storage limit)."
- Risk: "Your existing online backup is safe. Nothing new reaches the cloud until the account problem is fixed."
- Steps: 1 "FWD Support checks the Google Cloud billing and quota pages."

#### Deletions (G3)

**AAM-DEL-01 - Deletions held: more files deleted than the safety limit** [v1 DEL-01]. K ACTION, S COPY_ONLY, R no, Cl copy_only, W you.

- What: "Since the last backup, {count} files were deleted from {source}. That is more than the safety limit of {allowance} files, so tonight's {target} copied every new and changed file but did not delete anything. The largest deletions are in:\n{top_folders}"
- Risk: "No data is lost. The deleted files are still in the backup, which is what you want if they were deleted by mistake or by a virus (ransomware)."
- Steps: 1 "Ask your team whether those folders were deleted or moved on purpose." 2 "If yes: open the dashboard and click \"Allow cleanup\" (or \"Allow cleanup and run now\"). If no or unsure: do not click; call support. Until then the backup keeps copying new files and keeps the old ones."

**AAM-DEL-02 - Planned deletions could not be counted** [v1 DEL-02]. K ACTION, S FAILED, R if transport, Cl run_failed, W support.

- What: "Before copying, the backup counts how many files it would delete. That count failed, so we did not start the {target} of {fy}."
- Risk: "Nothing was copied or deleted. Changes made after {last_good} are not yet in the {target}."
- Steps: 1 "NEXT" 2 "If you get this mail, FWD"

**AAM-DEL-03 - Stopped at the delete limit during the backup** [v1 DEL-03]. K ACTION, S BLOCKED backstop, R no, Cl blocked (BACKSTOP), W you, support.

- What: "During the {target} of {fy}, more files were about to be deleted than were counted just before it started, and the safety stop ended the backup after {count} deletions."
- Risk: "At most the files already deleted are gone from the mirror copy; they are still in the older versions (NAS _versions folder, or Google Cloud file versions). Nothing more is deleted until a person decides."
- Steps: 1 "Ask your team whether many files were just deleted or moved on purpose." 2 "If yes: open the dashboard and click \"Allow cleanup\". If no or unsure: do not click; call support."

#### Checks

**AAM-CHK-01 - Daily check found differences after the copy** [v1 CLD-09]. K ACTION, S CHECK_FAILED, R no, Cl run_failed, W support.

- What: "After tonight's {target} of {fy}, the check found {count} files that differ between {source} and the backup."
- Risk: "Those files may not be backed up correctly. All other files were checked and are fine."
- Steps: 1 "NEXT (it copies and checks again tonight)." 2 "If you get this mail again, forward it to support; the list of files is on the dashboard."

**AAM-CHK-02 - Daily check could not run** [new]. K ACTION, S CHECK_FAILED, R no, Cl run_failed, W support.

- What: "Tonight's {target} of {fy} copied the files, but the check after the copy could not run, so we cannot prove the copy is complete."
- Risk: "Probably not, but it is not proven for tonight's changes."
- Steps: 1 "NEXT" 2 "If you get this mail again, FWD"

#### Clock

**AAM-CLK-02 - Server clock could not be checked (offline)** [v1 CLK-02]. K INFO (detail only, no mail), S -, R -, Cl -, W nobody.

- What: "The server could not reach Google to check its clock. The backup ran normally."
- Risk: "No."
- Steps: 1 "Nothing urgent. If this shows every day, ask your IT person to allow HTTPS to storage.googleapis.com."

**AAM-CLK-03 - Server clock is wrong** [v1 CLK-01 + CLK-03]. K ACTION, S FAILED, R no, Cl clock, W it.

- What: "The server's clock is {skew}. A wrong clock can put files in the wrong financial year, so the backup did not start."
- Risk: "Your existing backups are safe. Nothing new is backed up until the clock is right."
- Steps: 1 "Correct the server's date and time (Windows Settings, Time and language, Sync now)." 2 "Then press Run now on the dashboard. You get a mail when it is fixed."

#### Financial year

**AAM-FY-01 - Final backup of the previous financial year never succeeded** [v1 ROL-02]. K ACTION, C yes, S (maintenance), R no, Cl final, W you, support.

- What: "The last backup of {fy} to the {target} has not succeeded since 1 April, and the deadline {deadline} has passed. The backup has stopped trying {fy} for this location until you decide."
- Risk: "Changes made to {fy} files after {last_good} are not in this backup. Everything else is backed up normally."
- Steps: 1 "Open the dashboard. Click \"Try 7 more days\" to keep trying (fix the problem shown there first), or \"Accept and retire\" if the missing changes do not matter." 2 "If unsure, call support before clicking."

**AAM-FY-02 - A retired financial-year folder changed** [new, H18]. K WARNING, S (weekly_audit), R no, Cl retired_changed, W you.

- What: "Files in {fy} changed after {retired_at}, when that year stopped being backed up to the {target}. Someone may be editing closed books."
- Risk: "The latest changes to {fy} are not in this backup. Older {fy} files are still backed up."
- Steps: 1 "If the change was intended, open the dashboard and click \"Back up this FY for 7 more days\"." 2 "If nobody should have changed {fy}, ask your team who did."

**AAM-FY-03 - Next financial-year folder could not be created** [v1 ROL-07 meaning]. K WARNING, S (maintenance), R no, Cl system, W it.

- What: "The backup tried to create the folder {fy} inside {source} for the coming financial year, but Windows refused."
- Risk: "No, not yet. Files saved in {fy} are backed up once the folder exists."
- Steps: 1 "Create the folder {fy} inside {source} by hand." 2 "If that fails too, forward this email to support."

#### Weekly audit

**AAM-AUD-01 - Weekly safety audit found differences** [v1 AUD-01]. K ACTION, S AUDIT_FAILED, R no, Cl audit, W support.

- What: "The weekly safety audit compared every file of {fy} and found {count} files that differ between {source} and the {target}."
- Risk: "Those files may not be backed up correctly. Do not delete anything."
- Steps: 1 "FWD The list of files is on the dashboard (run details)."

**AAM-AUD-02 - Weekly safety audit could not finish** [v1 AUD-02]. K WARNING, S AUDIT_INCOMPLETE, R no, Cl audit, W nobody, support.

- What: "The weekly safety audit of the {target} could not finish. This does not mean your files differ."
- Risk: "No. The nightly backups and daily checks continue."
- Steps: 1 "Nothing if it works next week." 2 "Tell support if it keeps happening."

#### Locked files

**AAM-LCK-01 - A file has not been backed up because it is always open** [v1 LAN-02 meaning]. K ACTION, S (LOCKED_FILES), R no, Cl locked, W you.

- What: "{path} has not been backed up to the {target} for {days} days, because a program keeps it open at backup time."
- Risk: "The latest version of this one file is not in the backup. All other files are backed up."
- Steps: 1 "Close the program that keeps it open (for example Tally or Excel) before the backup time." 2 "If it must stay open, ask us about VSS."

#### Runs

**AAM-RUN-01 - Backup reached its time limit** [v1 CLD-07 / LAN-03]. K WARNING, S PARTIAL time_limit, R no, Cl run_failed, W nobody, support.

- What: "The {target} of {fy} reached its time limit of {hours} hours and stopped; the rest follows in the next backup."
- Risk: "Files not yet copied tonight are protected by the older backup copy only."
- Steps: 1 "Nothing if this happens once (for example after a day with many changes)." 2 "If it keeps happening, tell support: the time limit may be too short."

**AAM-RUN-02 - Some files could not be copied** [v1 LAN-02]. K WARNING, S PARTIAL errors, R no, Cl run_failed, W you.

- What: "During the {target} of {fy}, {count} files could not be copied. All other files were copied. No files were deleted from the backup tonight."
- Risk: "The latest versions of those files are not in the backup yet."
- Steps: 1 "NEXT (tonight's backup tries them again)." 2 "If you get this mail again, forward it to support; the list is on the dashboard."

**AAM-RUN-03 - A financial year was skipped: no time left tonight** [new]. K WARNING, S MISSED budget, R no, Cl run_failed, W nobody, support.

- What: "The {target} ran out of its nightly time before it reached {fy}, so {fy} was skipped tonight."
- Risk: "Changes to {fy} after {last_good} wait for the next backup."
- Steps: 1 "Nothing if this happens once." 2 "If it keeps happening, tell support: the time limit may be too short."

**AAM-RUN-04 - Backup was interrupted** [v1 SYS-02]. K ACTION, S ABANDONED, R after_crash row, Cl run_failed, W you.

- What: "The {target} of {fy} was interrupted (the server restarted or the backup program stopped) and the automatic re-run did not succeed."
- Risk: "Your existing backup is safe. Changes made after {last_good} may not be backed up yet."
- Steps: 1 "If the server restarted for Windows Update: nothing; tonight's backup runs again." 2 "Tell support if this keeps happening."

**AAM-RUN-05 - Backup was interrupted twice and was stopped** [new]. K ACTION, C yes, S ABANDONED, R no, Cl crash_loop, W support.

- What: "The {target} of {fy} was interrupted twice in a row, so it was not started a third time."
- Risk: "Changes made after {last_good} are not backed up to this location until it is fixed."
- Steps: 1 "FWD now." 2 "Support can start it again with Run now once the cause is fixed."

**AAM-RUN-06 - Scheduled backup did not run** [v1 SYS-07]. K WARNING, S MISSED gap/superseded, R no, Cl run_failed, W nobody, support.

- What: "{missed} scheduled runs of the {target} did not take place (the server was off, or the backup was still busy with earlier work)."
- Risk: "Nothing was changed. Changes made after {last_good} wait for the next backup."
- Steps: 1 "Nothing if the next backup works." 2 "Tell support if this keeps happening: the server may be switched off at night."

**AAM-RUN-07 - Initial backup complete: nightly protection active** [new]. K INFO, S SUCCESS, R -, Cl -, W nobody.

- What: "The first full copy to the {target} has finished ({gb}). From now on only changes are copied each night."
- Risk: "No. Your files are now protected in the {target}."
- Steps: 1 "Nothing. If you do not get the Monday weekly report, call us."

#### System

**AAM-SYS-03 - Backup overdue** [v1 SYS-03]. K ACTION, S (watchdog), R no, Cl stale, W you, support.

- What: "The {target} has had no good backup since {last_good}, longer than its schedule allows."
- Risk: "Changes made after {last_good} are not in this backup."
- Steps: 1 "Open the dashboard and look at the latest runs of the {target}." 2 "FWD"

**AAM-SYS-05 - Server disk almost full** [v1 SYS-05]. K ACTION, S FAILED, R no, Cl run_failed, W it.

- What: "The server disk that holds the backup program's records has only {free} free, so the backup did not start."
- Risk: "Your existing backups are safe. Nothing new is backed up until space is freed."
- Steps: 1 "Free space on the server's system disk (C:)." 2 "Call support if unsure what to delete."

**AAM-SYS-10 - Backup database was restored from last night's copy** [new]. K WARNING, S (startup), R -, Cl -, W nobody, support.

- What: "The backup program's records were damaged and were restored from the copy of {when}. Records of runs after that time are missing."
- Risk: "No. Your backups themselves are not affected; only the history shown on the dashboard is shorter."
- Steps: 1 "Nothing. Tell support if this happens again."

**AAM-SYS-11 - Backup database is damaged and could not be restored** [new]. K ACTION, C yes, S (watchdog fallback), R no, Cl system, W support.

- What: "The backup program's records are damaged and no good copy could be opened, so the backup program does not start."
- Risk: "Your existing backups are safe, but no new backups run until this is fixed."
- Steps: 1 "FWD now."

**AAM-SYS-12 - Settings file is invalid: backups stopped** [new]. K ACTION, C yes, S (watchdog fallback), R no, Cl system, W support.

- What: "The backup program's settings file has an error, so the backup program does not start."
- Risk: "Your existing backups are safe, but no new backups run until this is fixed."
- Steps: 1 "FWD now. Do not edit the settings file by hand."

**AAM-SYS-13 - Unexpected program error** [v1 SYS-06]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "Something unexpected went wrong in the backup program during the {target}."
- Risk: "Your existing backup is safe. Changes made after {last_good} may not be backed up yet."
- Steps: 1 "FWD"

**AAM-SYS-14 - Stored passwords cannot be read** [new]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "The backup program could not read its stored passwords and keys on this server."
- Risk: "Your existing backups are safe, but no new backups run until this is fixed."
- Steps: 1 "FWD now."

#### Service (watchdog)

**AAM-SVC-01 - Backup service stopped and could not be restarted** [v1 SVC-01]. K ACTION, C yes, S (watchdog), R no, Cl service, W support.

- What: "The backup program on the server is stopped and could not be started again automatically."
- Risk: "Your existing backups are safe, but no new backups run until it is fixed."
- Steps: 1 "FWD now."

**AAM-SVC-02 - Backup service hung while stopping and was killed** [v1 SVC-02]. K WARNING, S (watchdog), R no, Cl service, W nobody, support.

- What: "The backup program did not stop properly and was ended by the watchdog."
- Risk: "No. An interrupted backup re-runs by itself."
- Steps: 1 "Nothing. Tell support if this keeps happening."

**AAM-SVC-03 - Automatic restarts paused (too many in one hour)** [v1 SVC-03]. K ACTION, C yes, S (watchdog), R no, Cl service, W support.

- What: "The backup program restarted too often within one hour, so automatic restarts are paused to avoid a loop."
- Risk: "Your existing backups are safe, but no new backups run until it is fixed."
- Steps: 1 "FWD now."

**AAM-SVC-04 - Backup service stopped responding and was restarted** [v1 SVC-04]. K WARNING, S (watchdog), R no, Cl service, W nobody, support.

- What: "The backup program stopped responding and was restarted by the watchdog."
- Risk: "No. An interrupted backup re-runs by itself."
- Steps: 1 "Nothing. Tell support if this keeps happening."

#### Tool

**AAM-TOOL-01 - Backup tool version mismatch** [new]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "The copy tool on the server is {version}, not the version this backup program was tested with."
- Risk: "Your existing backups are safe. Nothing new is backed up until the right version is installed."
- Steps: 1 "FWD Support reinstalls the backup program."

**AAM-TOOL-02 - Backup tool stopped making progress and was stopped** [new]. K ACTION, S FAILED, R yes, Cl run_failed, W support.

- What: "The {target} of {fy} made no progress for 30 minutes (or ran past its time) and was stopped."
- Risk: "Your existing backup is safe; nothing is deleted after a stop. Changes made after {last_good} may not be backed up yet."
- Steps: 1 "NEXT" 2 "If you get this mail, FWD"

**AAM-TOOL-03 - Backup tool missing or cannot start** [v1 SYS-04]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "The copy tool the backup needs is missing on the server or could not start (an antivirus may have blocked it)."
- Risk: "Your existing backups are safe. Nothing new is backed up until it is fixed."
- Steps: 1 "FWD"

**AAM-TOOL-04 - Backup tool result could not be trusted** [v1 CLD-08 / LAN-04]. K ACTION, S FAILED, R no, Cl run_failed, W support.

- What: "The {target} of {fy} ended in an unexpected way, so we cannot prove every file was copied."
- Risk: "Your existing backup is safe; nothing is deleted in this case. Changes made after {last_good} may not be backed up yet."
- Steps: 1 "NEXT (it re-checks every file)." 2 "If you get this mail again, FWD"

#### Mail and reports (no mail of their own)

**AAM-MAIL-01 - Gmail rejected the app password** [new]. K NONE (banner + Event Log 2100), Cl mail, W you, support.

- What: "Gmail refused the app password, so the backup program cannot send emails."
- Risk: "Backups continue, but you will not be told about problems by email."
- Steps: 1 "Create a new app password in the Google account of the sending address and paste it on the dashboard Settings page."

**AAM-MAIL-02 - Mail could not be sent** [new]. K NONE (banner + Event Log 2100), Cl mail, W it, support.

- What: "The backup program could not send an email (no connection to the mail server, or the mail was refused)."
- Risk: "Backups continue, but you may miss a warning by email. The dashboard shows every problem."
- Steps: 1 "Check the server's internet connection." 2 "If this banner stays, call support."

**AAM-RPT-01 - No backups recorded in this period** [v1 RPT-01]. K NONE (report line; report subject gets ATTENTION), Cl -, W support.

- What: "No backup run of the {target} was recorded in {period}."
- Risk: "Changes made after {last_good} may not be backed up."
- Steps: 1 "Call support now."

Phrase expansion: wherever a step text above contains `NEXT` or `FWD` as a word, catalog.go stores the expanded
sentence (the constants are Go string constants joined at build time; the stored template never contains the
tokens `NEXT`/`FWD`; test FLT-009).

### s6.5 Variables (the only allowed placeholders)

Every value is a complete noun phrase; texts are written so the fallback reads correctly in place.

| Name              | Meaning                                                                                                                                                  | Caller formats as             | Fallback                           |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------- | ---------------------------------- |
| `target`        | target name `cloud`/`nas` (Render maps it, s6.2 step 3)                                                                                              | raw name                      | `backup`                         |
| `source`        | the pass source folder (`source.path` or `source.path\<fy>`)                                                                                         | path                          | `the backup source folder`       |
| `dest`          | the target location: cloud `the Google Cloud bucket <bucket>[/<prefix>]`, NAS the UNC path                                                             | as stated                     | `the backup location`            |
| `fy`            | FY name                                                                                                                                                  | `FY26-27`                   | `the financial year`             |
| `count`         | the run's number of interest (planned real deletes, differing files, failed files, deletions before backstop, fail nights, destination files for SRC-03) | FormatCount                   | `an unknown number of`           |
| `allowance`     | delete allowance of this pass                                                                                                                            | FormatCount                   | `the set number of`              |
| `top_folders`   | up to `DiffTopFolders` lines `- <path>: <n> files (<size>)` joined by `\n`                                                                         | as stated                     | `(the list is on the dashboard)` |
| `free`          | free bytes                                                                                                                                               | FormatBytes                   | `an unknown amount`              |
| `needed`        | needed bytes (planned bytes + `MinFreeNASBytes`)                                                                                                       | FormatBytes                   | `more space`                     |
| `gb`            | total bytes uploaded                                                                                                                                     | FormatBytes                   | `all files`                      |
| `last_good`     | started_at of the newest good backup of (target, fy); none: the text `the start of the backups`                                                        | FormatDateTime                | `the last good backup`           |
| `deadline`      | final_deadline                                                                                                                                           | FormatDate                    | `the deadline`                   |
| `retired_at`    | fy_retired_at                                                                                                                                            | FormatDate                    | `it stopped being backed up`     |
| `hours`         | the target's `max_hours` (or `FirstUploadSessionHours`)                                                                                              | decimal                       | `the set number of`              |
| `path`          | locked file path relative to the source                                                                                                                  | as is                         | `a file`                         |
| `days`          | nights of the locked streak                                                                                                                              | decimal                       | `several`                        |
| `nas_host`      | host part of `nas.path`                                                                                                                                | as is                         | `the NAS`                        |
| `missed`        | `missed_count` (gap) or 1 (superseded)                                                                                                                 | decimal                       | `One or more`                    |
| `skew`          | e.g. `14 minutes ahead of the correct time` / `2 hours behind ...` / `behind the time of its last backup`                                          | text                          | `more than 10 minutes off`       |
| `version`       | version found                                                                                                                                            | as is                         | `a different version`            |
| `when`          | time of the DB copy                                                                                                                                      | FormatDateTime                | `last night`                     |
| `period`        | report period text                                                                                                                                       | `1 Nov 2026 to 30 Nov 2026` | `this period`                    |
| `dashboard_url` | `<public_url>/runs/<id>` or `/status`                                                                                                                | as is                         | `the dashboard`                  |

`dashboard_url` is not used inside the texts above: notify appends the link line to every body (03 s7.1). It is in
the table so a future text may use it.

Note on `missed` at the start of a sentence (RUN-06): the fallback is capitalised `One or more`; a numeric value is
inserted as is ("3 scheduled runs ..."). `missed == 1` renders "1 scheduled runs"; (R3, resolved) this plural lapse is accepted: the caller passes the number only and
Builders implement exactly the template; nobody special-cases 1.

## s7 External commands and system calls

None.

## s8 Config keys and constants used

`DiffTopFolders`, `MinFreeNASBytes`, `FirstUploadSessionHours` appear only in the caller's formatting of variables.
`WakeTimeout` (900 s) is written as "15 minutes" in NAS-02 and `StallLines` as "30 minutes" in TOOL-02; test FLT-011
checks these literal sentences match the constants (if a constant changes, the test fails and the text is updated).
`ClockSkewLimit` appears as "10 minutes" in the `skew` fallback (FLT-011 too).

## s9 Logging and events

None in this package. notify logs `Missing` (event `mail`, WARN) and unknown codes (event `mail`, ERROR, field `code`).

## s10 Failure behaviour

| Failure                                                                        | Behaviour                                       |
| ------------------------------------------------------------------------------ | ----------------------------------------------- |
| all infrastructure rows (crash, clock, disk, SMB, rclone, DB, config, secrets) | not applicable (pure data)                      |
| unknown code passed to Render                                                  | renders AAM-SYS-13; caller logs                 |
| variable missing                                                               | fallback text, name in Missing; mail still sent |
| value with control characters / huge value                                     | cleaned and truncated (s6.2 step 2)             |

## s11 Security notes

- Texts never contain secrets; variables must never carry passwords or keys (callers pass paths, counts, names).
- `dest` for cloud shows the bucket name, never the key or client email.
- Locked file paths and folder names are client data and go only to the configured recipients (same as v1).

## s12 Must NOT be in this module

| Not here                                                        | Owner                                                          |
| --------------------------------------------------------------- | -------------------------------------------------------------- |
| choosing a code for a run                                       | rclone (classifier, transport), runner, guard, watchdog, maint |
| subjects, recipients, HTML layout, dashboard link line, repeats | notify                                                         |
| incident keys                                                   | notify (03 s7.2)                                               |

## s13 Tests

| ID      | Layer | Scenario                                                                                                 | Inputs                                                                                                               | Expected                                                                                                                                                       | M  |
| ------- | ----- | -------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- | -- |
| FLT-001 | unit  | catalogue covers 03 s6 exactly                                                                           | All() codes vs the list of 63 codes typed into the test from 03 s6                                                   | equal sets, no duplicates                                                                                                                                      | M1 |
| FLT-002 | unit  | kind, class, critical columns match 03 s6                                                                | every code                                                                                                           | Kind/Class per 03 table; Critical true exactly for FY-01, RUN-05, SYS-11, SYS-12, SVC-01, SVC-03                                                               | M1 |
| FLT-003 | unit  | titles equal 03 s6 titles and have no `{`                                                              | every code                                                                                                           | exact string, no brace                                                                                                                                         | M1 |
| FLT-004 | unit  | every placeholder in every template is in the s6.5 table and in `Vars`, and every `Vars` name occurs | every code                                                                                                           | true                                                                                                                                                           | M2 |
| FLT-005 | unit  | every entry has non-empty What, Risk, 1-2 Steps, >= 1 Who                                                | every code                                                                                                           | true                                                                                                                                                           | M2 |
| FLT-006 | unit  | Lookup unknown                                                                                           | ``, `AAM-XXX-99`, `aam-src-01`                                                                                   | AAM-SYS-13 entry, false                                                                                                                                        | M1 |
| FLT-007 | unit  | Render all vars present                                                                                  | AAM-DEL-01 with count, allowance, source, target=cloud, top_folders (2 lines)                                        | exact expected strings; Missing empty; `online backup (Google Cloud)` used                                                                                   | M2 |
| FLT-008 | unit  | Render with no vars                                                                                      | every code, empty map                                                                                                | no `{` left; Missing = sorted Vars of the entry; texts contain each fallback                                                                                 | M2 |
| FLT-009 | unit  | tokens NEXT/FWD never stored                                                                             | every template                                                                                                       | no word `NEXT`, `FWD`                                                                                                                                      | M2 |
| FLT-010 | unit  | value cleaning                                                                                           | value with `\t`, `\r`, 600 runes; `\n` in `path` vs `top_folders`                                          | spaces; truncated to 500 + `...`; newline kept only in top_folders                                                                                           | M2 |
| FLT-011 | unit  | literal durations match constants                                                                        | NAS-02, TOOL-02, skew fallback                                                                                       | `15 minutes` == WakeTimeout, `30 minutes` == StallLines x StatsInterval, `10 minutes` == ClockSkewLimit                                                  | M2 |
| FLT-012 | unit  | TargetPhrase                                                                                             | `cloud`, `nas`, ``, `CLOUD`                                                                                    | phrases; `backup`; `backup`                                                                                                                                | M1 |
| FLT-013 | unit  | FormatBytes boundaries                                                                                   | 0, 1023, 1024, 1536, 1048575, 5 GiB, 1 TiB+1                                                                         | `0 B`, `1023 B`, `1.0 KiB`, `1.5 KiB`, `1024.0 KiB`, `5.0 GiB`, `1.0 TiB`                                                                        | M1 |
| FLT-014 | unit  | FormatCount                                                                                              | 0, 999, 1000, 1234567, -5                                                                                            | `0`, `999`, `1,000`, `1,234,567`, `-5`                                                                                                               | M1 |
| FLT-015 | unit  | FormatDate / DateTime use IST                                                                            | 2027-04-30T20:00:00Z                                                                                                 | `1 May 2027`, `1 May 2027 01:30`                                                                                                                           | M1 |
| FLT-016 | unit  | retired entry still renders                                                                              | test-only catalogue copy with Retired=true                                                                           | Lookup ok, Render text                                                                                                                                         | M2 |
| FLT-017 | unit  | Who display words                                                                                        | each Who                                                                                                             | per s6.2 step 6                                                                                                                                                | M1 |
| FLT-020 | unit  | Retryable / FatalTransport (R3 F)                                                                        | every catalogue entry; unknown code; `AAM-CLD-01` (yes), `AAM-CLD-03` (no), an entry with Retry `if transport` | Retryable == (Retry == "yes"); false; FatalTransport true exactly for the 7 codes                                                                              | M0 |
| FLT-021 | unit  | code constants (R3 F)                                                                                    | parse `codes.go` constants vs `All()`                                                                            | identical sets                                                                                                                                                 | M0 |
| FLT-018 | unit  | All() sorted and a copy                                                                                  | mutate the returned slice                                                                                            | catalogue unchanged                                                                                                                                            | M1 |
| FLT-019 | unit  | plain-English lint                                                                                       | every template                                                                                                       | no word from the deny list `rclone`, `exit code`, `SMB`, `JSON`, `stderr`, `UUID`, `null` (exception: none) and no sentence longer than 40 words | M2 |

## s14 Mutation-check targets

- Render: fallback applied only when value absent but not when empty (FLT-008 with `""` values).
- Critical flag on any other code (FLT-002).
- TargetPhrase case-insensitive mapping (FLT-012 `CLOUD` -> `backup`).
- FormatBytes `>=` vs `>` at 1024 (FLT-013).

## s15 UNVERIFIED items and open questions

- (R3 F) `buildinfo.IST()` is owned by spec 28 (s3.1); no PROPOSED-ADD remains.
- Open: RUN-06 with `missed == 1` reads "1 scheduled runs" (s6.5 note). Opus may allow compose to pass the phrase.
- No UNVERIFIED facts.
