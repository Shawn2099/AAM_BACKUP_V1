# AAM Cloud Setup (support tool)

AAM Cloud Setup prepares a client's Google Cloud for AAM Backup, and (optionally) the Gmail app password for the alert e-mails. Later it is also the one place where support manages the client's Google side: people, the backup key, check and repair, and a budget alert. Nobody needs the Google console. Support runs it, signed in as the CLIENT's Google account. It is a separate program (P297). AAM Backup does not include it and uses no Google SDK: AAM Backup talks to the cloud storage only through rclone with the key file.

On site there is no AI help and no searching (P300). So the tool opens every Google page it needs by itself, and says in one line what to click.

Program: `AAMCloudSetup.exe`, in the AAM Support Kit (build the kit with `tools\support_kit\build_kit.ps1`). Source and tests: `tools/cloudsetup/` (its own Go module).

**gcloud (P309).** The tool does its Google work with Google's own command line tool, gcloud. The kit carries it as ONE file, Google's zip unchanged, in the folder `gcloud` next to `AAMCloudSetup.exe` (Windows x86_64 with bundled Python, version and SHA256 pinned in `tools/cloudsetup/gcloud.pin` and built into the exe, Apache License 2.0, 107 MB; unpacked 380 MB and 34,291 files). Nothing is installed.

**The Google tools on the PC (P310).** The first time on a PC, the tool checks the zip's SHA256 against the pin and unpacks it into `%LOCALAPPDATA%\AAMCloudSetup\gcloud-<version>` and says `Preparing Google tools (one time, about 1-3 minutes)... N%` (43 s to 95 s on the dev PC with Defender; about 1 GB must be free on that drive). If that path is too long for gcloud's deepest file (the bundled Python allows 260 characters, so the tool keeps the whole path within 240) or cannot be written, it uses `C:\AAMgcloud\gcloud-<version>` (Run as administrator if it cannot make that folder). Later runs check the copy (a marker file with the zip's SHA256, the number and size of the files, and `gcloud version`) and use it at once (about 6 s); a broken or half copy is deleted and unpacked again. A second Cloud Setup window waits while the first one prepares. `CLEAN UP.cmd` (or `AAMCloudSetup.exe -remove-google-tools`) removes the tools; Cloud Setup unpacks them again next time. Never unpack the zip by hand. There is no OAuth client of ours, no app to verify and no test-user list: the sign-in page says **Google Cloud SDK**, Google's own app.

Run it **on the main server or on your own Windows PC** (Windows 10 / Server 2016 or newer), from the kit folder. Keep the kit path short (under 150 characters, for example `C:\AAMKit`).

## 1. What happens in one run

1. The tool makes a new, empty gcloud settings folder in TEMP (`aam-gcloud-...`) only for this run. gcloud prompts, usage reporting and the survey are off. If an earlier run was killed, the tool first signs that old folder out and deletes it.
2. **Sign-in.** `gcloud auth login` opens the Google sign-in page in a private window: Chrome Incognito, else Edge InPrivate. With neither, the tool stops at the start and says what to do (install one, or run the tool on another PC and copy the key file and AAM Cloud values.txt to the kit folder on the main server). Sign in with the client's Gmail. Google asks to allow **Google Cloud SDK**: press Allow. The tool then shows **Signed in as** and the Gmail.
3. The **menu** (below). Choose 6 at the end.
4. **Sign out and clean up**: `gcloud auth revoke --all` (Google cancels the sign-in), then the settings folder is deleted. This also happens after an error and after Ctrl+C. Close the private window.

Every gcloud command is written to `AAM Cloud Setup.log` in the kit folder, with OK or FAILED and the time. Keys, tokens and passwords are never written to the log or the screen.

## 2. The menu

```
1. Set up a new client (project, billing, cloud storage, backup key, e-mail)
2. People: who can see or manage the backups
3. Backup key: test the key file, list the keys, make a new key
4. Check and repair the cloud storage (settings, space used, rough cost)
5. Budget alert: an e-mail when the monthly cost reaches an amount
6. Sign out and clean up
```

Choices 2 to 5 find the client's project and cloud storage by our label `aam=backup`, or by the name (`...-aam-...` project, `...-aam-backup-...` cloud storage). If there is more than one, the tool asks which.

### 1. Set up a new client

Each client has one Google account, one firm and one cloud storage (Google calls it a bucket). The tool **checks the account first**, asks questions (every answer has a default: press Enter), shows the plan, then does the steps. Each step shows Passed or Failed. Each step is safe to run again.

Checks before any change (the tool opens the Google page in the private window, says what to click, waits for Enter, then checks again):

| Check | If it is not met |
|---|---|
| Google Cloud Terms of Service accepted (a new account fails on its first project) | Opens https://console.cloud.google.com/ : tick the Terms of Service, choose India, press Agree and Continue |
| A billing account exists | Opens https://console.cloud.google.com/billing/create : choose India, add the card, Start Billing |
| The billing account is open and linked | Opens https://console.cloud.google.com/billing : reopen the account, or make a new one |

Steps:

1. Makes the project "AAM Backup <firm>" with the label `aam=backup`, or uses the project you pick.
2. Links the billing account you pick, and checks that Google linked it.
3. Turns on the storage and iam services (waits and tries again by itself if Google is slow).
4. Makes the cloud storage: uniform access, public access blocked, versioning on, soft delete off, label `aam=backup`, and the lifecycle rules of `docs/gcs_lifecycle.json` (P205).
5. Makes the service account (default `aam-backup`).
6. Gives it `Storage Object Admin` on THIS CLOUD STORAGE ONLY. It never gives a role on the project.
7. Makes a JSON key and saves it (default: the kit folder, `<firm>-aam-key.json`) so that only your Windows user and the administrators of this PC can read it (the installer runs as an administrator, maybe another account).
8. Checks with the new key, as AAM Backup uses it: list, write a small test file, read it, delete it.
9. **Delete protection**: a lien on the project, so that nobody can delete the project (and with it all backups) by mistake. If this fails, it is only a warning: run Check and repair later.
10. **E-mail step** (optional, default yes), see section 4.
11. Saves `<firm>-aam-setup-summary.txt` and `AAM Cloud values.txt` next to the key (both are there before the wait below), and prints the values for the AAM Backup installer. Then it asks "Add people who may see or manage the backups now? (yes or no)". If the app password is on the clipboard, the tool then **waits**, as its last step: "Press C and Enter to copy the app password again. Press Enter when it is pasted in the installer." Leave the window open, do the NAS and the install, paste the app password in the installer, then press Enter. The tool says "The clipboard is cleared." The tool keeps the app password in memory only: if something else was copied in between (a file in Explorer, for example), press C and Enter to put it on the clipboard again. C can be pressed many times.
12. Asks "Add people who may see or manage the backups now? (yes or no)" (choice 2). Then the menu shows again.

The installer reads `AAM Cloud values.txt` and fills its boxes that file and fills its boxes (P304, `FIELD_NAMES.md`). The values file has the same labels as the installer boxes and no secrets.

Questions and defaults:

| Question | Default |
|---|---|
| Firm name | none (type it) |
| Project | make a new one, "AAM Backup <firm>" |
| Billing account | the first in the list |
| Location | asia-south1 (Mumbai); also asia-south2, asia-southeast1, europe-west1, us-central1, or type one |
| Cloud storage name | `<firm>-aam-backup-<6 letters or digits>` (checked against the naming rules and for a free name) |
| Folder inside the cloud storage (the `cloud.prefix` of AAM Backup) | empty. The FY folders are then at the root. |
| Old versions to Coldline after | 1 day |
| Newer versions to keep | 2 |
| Delete old versions after | 92 days |
| Archive after | 365 days |
| Stop unfinished uploads after | 7 days |
| Service account name | aam-backup |
| Key file | `<firm>-aam-key.json` in the folder of the exe (the kit folder) |

### 2. People

Shows who has access to the cloud storage, with the role. The signed-in Gmail (the client's own, the owner of the project) is shown first and is **never removed**. The service account of AAM Backup is shown too and cannot be removed here.

- **Add viewers** or **add admins**: type one or more Gmail addresses, separated by commas or one per line, then an empty line. Each address is checked. If Google says an address is not a Google account, the tool says so: that person must first make a Google account with that e-mail address.
- **Remove a person**, after a yes/no question.
- The roles are given **on the cloud storage only, never on the project**:

| Kind | Google roles (on the cloud storage) | What the person can do |
|---|---|---|
| Viewer | `roles/storage.objectViewer` and `roles/storage.legacyBucketReader` | See the files and folders in the Google console and download them. Cannot change or delete anything. The second role lets the console open the cloud storage page. |
| Admin | `roles/storage.admin` | Everything on this cloud storage: change settings and people, delete files. Use it only for the client's own IT person. The delete protection protects the project, not single files. |

The tool saves the list in `AAM Cloud people.txt` (kit folder) with the console link `https://console.cloud.google.com/storage/browser/<name>`. Give that link to the people: they sign in with their own Gmail.

**Download cost.** Looking at the list is free. Downloading costs money: data out of Google to India is about US$0.12 per GB, and old versions in Coldline or Archive cost a retrieval fee on top (about US$0.02 or US$0.05 per GB). A restore should normally be done with AAM Backup, not by download in the console.

### 3. Backup key

- **Test the key file**: finds `*-aam-key.json` in the kit folder (or asks for the path) and does the same check as AAM Backup: list, write, read, delete a test file.
- **List the keys** of the service account, with their dates. The key in the kit folder is marked.
- **Make a new key and remove the old ones**: after a yes/no question it makes a new key, saves it, tests it, and only when the test passes deletes the old keys. If saving fails, the new key is deleted again in Google. Then **AAM Backup needs the new key**: on the dashboard Settings, Cloud, Google Cloud Key, Upload Key (or install AAM Backup again). Until then the backup to the cloud fails.

### 4. Check and repair

Compares the cloud storage with our settings and prints one line for each: location, versioning, soft delete, public access, uniform access, the lifecycle rules (against ours), the service account and its role, the delete protection, the people, the space used (current files and old versions) and a **rough monthly cost**. The cost uses these list prices (USD per GB a month, they change; the live page is https://cloud.google.com/storage/pricing): Standard 0.023 for the current files, Coldline 0.006 for old versions (Archive 0.0025 after 365 days). Mumbai prices are a little higher. The line says "about".

Then: **1 Repair** (puts our settings, the rules, the role of the service account and the delete protection back; people are not changed), **2 Remove the delete protection** (you must type the project ID; only when the client wants to delete the project), **3 Back**.

### 5. Budget alert

Asks a monthly amount in the currency of the client's billing account (for example INR). Makes or updates a budget "AAM Backup <project>" for this project only, with e-mails at **50%, 90% and 100%** of the amount. Google sends them to the billing administrators of the billing account (the client). A budget only warns: it never stops the backup or the billing. The tool turns on the Cloud Billing Budget API in the project first.

## 3. The gcloud commands (for development and the log)

| Action | Commands |
|---|---|
| Sign-in | `auth login --brief`, `config get account` |
| Account checks | `projects list`, `billing accounts list` |
| Project | `projects describe`, `projects create ID --name= --labels=aam=backup` |
| Billing | `billing projects describe`, `billing projects link --billing-account=`, `billing accounts describe` |
| Services | `services enable storage.googleapis.com iam.googleapis.com` (budget: `billingbudgets.googleapis.com`) |
| Cloud storage | `storage buckets describe --raw`, `storage buckets create` (location, STANDARD, uniform access, public access prevention, soft delete 0, lifecycle file, label), `storage buckets update` (versioning, lifecycle, soft delete, uniform, public access, label), `storage buckets list --raw`, `storage du --summarize [--all-versions]` |
| Service account | `iam service-accounts describe / create` |
| Roles (people and the service account) | `storage buckets get-iam-policy`, `add-iam-policy-binding`, `remove-iam-policy-binding` (on `gs://<name>` only) |
| Keys | `iam service-accounts keys create - --key-file-type=json` (the key goes to the program, never to a file of gcloud), `keys list --managed-by=user`, `keys delete --quiet` |
| Key test | `storage objects list`, `storage cp`, `storage cat`, `storage rm`, run with the key file through `CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE` (as the service account, not as the client) |
| Budget | `billing budgets list`, `billing budgets create` / `update` (`--threshold-rule=percent=0.5/0.9/1.0`, `--filter-projects`) |
| Sign out | `auth revoke --all` |

**The one exception: the delete protection (lien).** gcloud has liens only in its alpha part, which the kit does not carry. So the tool calls the Resource Manager API (`https://cloudresourcemanager.googleapis.com/v3/liens`) itself, with the token from `gcloud auth print-access-token`. The token stays in memory. The log line says "(Resource Manager API, token from gcloud)".

## 4. The e-mail step (Gmail app password)

AAM Backup sends alerts and reports through Gmail with an **app password** (16 letters that Google makes for one program). After the key step the tool offers to make and test it. Default: yes.

1. **Sender.** The tool explains the choice: alerts from the client's own Gmail, or from a **separate sender Gmail** (recommended). Reason: when the owner of a Gmail changes the Google password, Google cancels its app passwords and the alerts stop. A sender Gmail that only AAM Backup uses is not touched when the client changes their own password.
2. **2-Step Verification.** The tool asks if it is on. If not, it opens https://myaccount.google.com/signinoptions/two-step-verification and says the code goes to the phone of the Gmail owner (for the client's Gmail: the client's phone). For a separate sender Gmail the tool first opens Google's "add account" page, so the person signs in with the sender Gmail in the same private window.
3. **App password.** The tool opens https://myaccount.google.com/apppasswords and says: name it "AAM Backup", press Create, copy the 16 letters. The person pastes them into the tool (nothing shows on the screen). Spaces do not matter. A text that is not 16 letters is refused with a fix line.
4. **SMTP test.** The tool logs in to smtp.gmail.com port 587 (STARTTLS, PLAIN login) and sends a test e-mail "AAM Cloud Setup test email" to an address that the person types (default: the sender Gmail). It shows Passed or Failed with a plain fix. On Failed the person can try again, paste the password again, or skip.
5. **The password is not saved.** It is not in the summary file and not in any file. The tool prints it once, masked except the last 4 letters, and offers to copy it to the clipboard (default yes). The tool uses the Windows clipboard API and sets the marks that keep it out of the clipboard history and the cloud clipboard. At the end it says "Press C and Enter to copy the app password again. Press Enter when it is pasted in the installer." The password stays in the memory of the tool only, so C puts it on the clipboard again if something else was copied in between. It clears the clipboard on Enter, on Ctrl+C and on exit, but only if the clipboard still holds the password. Run the tool on the main server, so the clipboard is there.

**Why there is no answers file.** The installer can read an answers file only as the whole first install (`/ANSWERS=<file>`). Cloud Setup does not know those answers, so a partial file would be refused. A file with a plain password is also not wanted on the PC. So the e-mail password is typed (or pasted) in the installer.

## 5. Options

`-dry-run` (print the plan only: no sign-in, no change), `-yes` (sign in, then Set up with every default; no menu, no e-mail step), `-firm "<name>"`, `-out <folder>`, `-no-mail` (skip the e-mail step), `-gcloud <folder>` (use this unpacked gcloud folder instead of the zip of the kit), `-problems` (print the table of known problems; with `-html` as HTML rows), `-check` (no sign-in, no network, no unpack: checks the SHA256 of the gcloud zip against the pin and says whether the Google tools are prepared on this PC and complete (only a note: a missing or broken copy is prepared again); ends with `Cloud Setup check: OK` and exit 0, or `FAILED` and exit 1; `0 - CHECK THIS KIT.cmd` uses it; with `-gcloud <folder>` it runs `gcloud version` of that folder), `-prepare-google-tools` (unpack or check the Google tools now, then stop), `-remove-google-tools` (delete them; refused while a Cloud Setup window uses them), `-clean-sign-ins` (cancel and delete a Google sign-in that a Cloud Setup window left in %TEMP% because it was closed with X or the PC was turned off; windows that still run are not touched; CLEAN UP.cmd runs it first), `-tools-dir <folder>` (another folder for the Google tools; the kit build uses it).

## 6. Build the program and the kit

- Only the program: `tools\cloudsetup\build.ps1` (`-OutDir <folder>`). It needs no file of ours: there is no sign-in ID to build in.
- The whole kit: `tools\build.ps1 -Version <v> -Installer`, then `tools\support_kit\build_kit.ps1 -Version <v>`. The first build downloads the pinned gcloud zip (about 107 MB) once into `tools\support_kit\gcloud_cache\` (not in git) and checks its SHA256 on every build; `-GcloudZip <zip>` uses a copy you already have. The build copies it unchanged to `gcloud\<zip name>` (its hash is in `SHA256SUMS.txt`), writes `gcloud - licence note.txt`, runs `AAMCloudSetup.exe -check`, then prepares the tools once in a temp folder with the kit's own exe (`-prepare-google-tools -tools-dir`), checks that copy and `gcloud version`, and removes it again. The result is `dist\AAM_Support_Kit_<v>\` (24 files, 138 MB) and a `.zip` (125 MB).
- A test kit: `tools\support_kit\make_fake_gcloud.ps1 -Out <dir>`, then `build_kit.ps1 ... -TestGcloudDir <dir>`. The build zips the small fake gcloud like Google's zip and builds AAMCloudSetup.exe with the tag `testseams`: START HERE says TEST KIT and `0 - CHECK THIS KIT.cmd` says NOT READY (the fake zip is not the pinned one; only the kit test sets `AAM_TEST_GCLOUD_SHA256`, which a release exe ignores). A real build never takes a folder, only the pinned zip.
- The build also refuses when `SITE_PROBLEM_CARD.md` is not what the sources make (run `tools\support_kit\make_problem_card.ps1`).
- Then run `0 - CHECK THIS KIT.cmd` in the kit: it must end with KIT IS READY. The one-time home rehearsal is OWNER_REHEARSAL.md.
- **A newer gcloud:** change the four lines of `tools/cloudsetup/gcloud.pin` (version, url, sha256, bytes), build the kit, run the smoke test (section 10) and the owner rehearsal again.

## 7. How to run it with the client

Before: the client has a Google account (Gmail) with a card ready, and the client's phone is nearby (BEFORE_YOU_INSTALL.md, the first section).

1. Double-click `1 - Run AAM Cloud Setup.cmd` in the kit folder. Optional: run `AAMCloudSetup.exe -dry-run` first and read the plan with the client.
2. A private browser window opens on the Google sign-in page. Sign in with the client's Gmail: the client types the password, or you type it if the client gave it to you (owner decision P299). Then press Allow for Google Cloud SDK.
   - If Google asks for a code or a phone check ("Verify it's you"), it goes to the client's phone.
3. Choose 1. If a check fails (Terms of Service, billing), the tool opens the Google page in the window. Do what the line says, then press Enter in the tool.
4. Answer the questions. Press Enter to take a default. Read the plan, then answer yes.
5. Wait for READY. Do the e-mail step (section 4). Answer yes to copy the app password to the clipboard.
6. The tool asks "Add people who may see or manage the backups now? (yes or no)". Add people if the client wants. Then it waits at "Press C and Enter to copy the app password again. Press Enter when it is pasted in the installer." Do NOT close the window and do NOT press Enter yet. Prepare the NAS PC (BEFORE_YOU_INSTALL.md, the NAS section). Drag `AAM NAS values.txt` into the kit's `NAS` folder with the mouse: Copy and Paste would replace the app password on the clipboard. Run the installer from the kit folder (INSTALL_AND_FIRST_DAY.md). On the installer page Email Account, paste the app password with Ctrl+V. Then press Enter in the Cloud Setup window: "The clipboard is cleared." If Ctrl+V pasted something else or nothing, press C and Enter in the Cloud Setup window and paste again. If the Cloud Setup window was closed, type the 16 letters, or make a new app password at https://myaccount.google.com/apppasswords in the private window.
7. After the Enter the menu shows again.
8. Choose 6, Sign out and clean up. Close the private window.
9. The key file and `AAM Cloud values.txt` must be in the kit folder on the main server, next to the installer. If Cloud Setup ran on another PC (or the key went to the fallback folder `Desktop\AAM Kit Output`), copy BOTH files into the AAM Support Kit folder on the main server; the final screen says so (P305). After the install, run `CLEAN UP.cmd` in the kit folder: it deletes `AAM NAS values.txt`, `AAM Cloud values.txt`, the key file, the setup summary, `NAS Prepare.log`, `AAM Cloud people.txt` and `AAM Cloud Setup.log`, and clears the clipboard, after a Y/N question. An old values file must not reach the next client. Keep the one backup copy of the key file in the folder `AAM Keys (keep safe)` on the support pen drive, OUTSIDE the kit folder: CLEAN UP.cmd never touches that folder.
10. If the client gave you the password: give the account back. Tell the client the setup is done and ask them to change the password. (This cancels app passwords made with that Gmail: this is why a separate sender Gmail is recommended.)

If the run stops, read the message, fix the cause and run the tool again with the same answers. It uses what is already there and does not make duplicates. One exception: every full Set up makes a **new key**. The old key stays valid until you remove it: choice 3, make a new key and remove the old ones.

**A later visit** (people, a new key, a check, a budget): run the tool, sign in with the client's Gmail, choose 2 to 5, then 6.

## 8. If a step fails

The tool prints a "Fix:" line itself. The table of known problems is in the program (`AAMCloudSetup.exe -problems`) and is copied into START HERE.html and the site problem card. The main ones:

| Message or sign | Cause | What the tool does, or what to do |
|---|---|---|
| Terms of Service not accepted | A new Google account must accept the Google Cloud terms | Opens https://console.cloud.google.com/ and waits for Enter |
| No billing account, or the account is closed | The client has no (open) billing account | Opens the billing page and waits for Enter |
| "...API has not been used" | Google is turning a service on | Waits and tries again by itself (up to 1 minute). If it keeps failing, run the tool again. |
| The cloud storage name is used by someone else | Names are unique in the world | Asks for a new name (suggests one) |
| The project ID is used by someone else | Same | Asks for a new ID |
| Permission denied (403) | Wrong Google account, or not the owner | Stops. Choose Sign out, run again, sign in with the client's own Gmail. |
| Sign-in failed (Cancel pressed, a timeout, the window closed) | The sign-in did not finish | Run again, sign in within 15 minutes and press Allow |
| "is not a Google account" (People) | The e-mail address has no Google account | The person makes a Google account with that address first |
| "Your Google organization blocks service account keys" | Organization policy (Workspace) | Stops. Ask the Google administrator to set "Disable service account key creation" to Not enforced for the project. Run again: it only makes the key. |
| "Maximum number of keys" | The service account has 10 keys | Choice 3 removes old keys, or the tool opens the service accounts page |
| The cloud storage exists in another location | A location cannot change | Use the same location, or another name |
| Key file: "the file could not be saved" | The folder is not writable | The tool tests the folder before the sign-in and asks for another folder. If saving still fails after Google made the key, the tool deletes that key in Google again. |
| Check with the new key fails | The key or the role is not yet known everywhere | The tool waits and tries again. If it keeps failing, do not install. |
| No internet, or `googleapis.com` unreachable | Network, proxy, firewall | Check the internet and port 443. gcloud uses the proxy of `HTTPS_PROXY` if set. |
| The gcloud zip is missing or changed | The kit was copied without it, or the copy is damaged | Delete the kit folder, extract the kit again, run `0 - CHECK THIS KIT.cmd` |
| The Google tools could not be prepared (space, folder, busy) | Less than about 1 GB free, no folder that can be written, or another Cloud Setup window | Do the fix the tool prints (the card lists each one) |

The summary file says NOT READY when a step failed. Do not install AAM Backup until it says READY.

## 9. Delete everything again (a test client)

Use this only for a test account.

1. Remove the delete protection: the tool, choice 4, then 2 (type the project ID).
2. Delete the project: Google Cloud console, IAM and Admin, Settings, Shut down. Google keeps it 30 days, then removes the cloud storage, the service account and the keys. Billing stops with the project.
3. Delete the key file, the summary, the values file, the people list and the log from the PC (`CLEAN UP.cmd`).
4. Cancel the app password: https://myaccount.google.com/apppasswords.

## 10. Tests

Run from `tools/cloudsetup/`: `go vet ./...` and `go test ./...`. The tests never call real Google. A FAKE gcloud (the test program itself, `fakegcloud_test.go`) keeps a small Google state and checks, for each action, the gcloud commands and flags, the mapping of Google errors to the known problems, that a second run changes nothing, that the sign-out and the delete of the settings folder happen also after an error, that no key or token reaches the log or the screen, and that the labels of the values file do not change.

The tests of the Google tools (`tools_test.go`) use small zips: first unpack, reuse, a broken copy each way (marker, missing, changed or extra file, half temp folder, gcloud does not start) unpacked again, a wrong or missing zip refused, bad names in the zip refused, low free space, remove, two windows at once, the lock of a killed process, a stop in the middle, a long path. The real smoke test of the pinned gcloud (no sign-in, nothing at Google): `$env:AAM_TEST_GCLOUD_ZIP = "<kit>\gcloud\<zip>"; go test -run TestRealGcloud -v .` (or `AAM_TEST_GCLOUD = <unpacked folder>`). With the zip it prepares the tools in a temp folder and times it (42.6 s, then 5.5 s to reuse), then it runs `gcloud version` and `gcloud config list` with the private settings folder and proves that nothing is written outside it (not in the gcloud folder, `%APPDATA%\gcloud`, the user profile or TEMP).

The kit tests: `tools\support_kit\check_kit_test.ps1 -Kit <test kit>` and `cleanup_test.ps1 -Kit <kit>` (build the test kit with `-TestGcloudDir`, section 6), and `problem_card_test.ps1`. The first live run is done by the owner, signed in (OWNER_REHEARSAL.md).
