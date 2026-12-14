# AAM Cloud Setup (support tool)

AAM Cloud Setup prepares a client's Google Cloud for AAM Backup, and (optionally) the Gmail app password for the alert e-mails. Support runs it, signed in as the CLIENT's Google account. It is a separate program (P297). AAM Backup does not include it and uses no Google SDK: AAM Backup talks to the cloud storage only through rclone with the key file.

On site there is no AI help and no searching (P300). So the tool opens every Google page it needs by itself, and says in one line what to click.

Program: `AAMCloudSetup.exe`, in the AAM Support Kit (build the kit with `tools\support_kit\build_kit.ps1`). Source and tests: `tools/cloudsetup/` (its own Go module). The program has the Google OAuth client **built in**. It needs no file next to it.

Run it **on the main server or on your own Windows PC**. It needs Google Chrome (tried first, Incognito window) or Microsoft Edge (InPrivate window). If neither is installed, the tool stops with a message: run it on a PC that has Chrome or Edge, or install Microsoft Edge. It never uses Internet Explorer.

## 1. What it does

Each client has one Google account, one firm and one cloud storage (Google calls it a bucket). The tool signs in, **checks the account first**, asks questions (every answer has a default: press Enter), then does these steps. Each step shows Passed or Failed. Each step is safe to run again.

Checks before any change (the tool opens the Google page in the same private window, says what to click, waits for Enter, then checks again):

| Check | If it is not met |
|---|---|
| Google Cloud Terms of Service accepted (a new account fails on its first project) | Opens https://console.cloud.google.com/ : tick the Terms of Service, choose India, press Agree and Continue |
| A billing account exists | Opens https://console.cloud.google.com/billing/create : choose India, add the card, Start Billing |
| The billing account is open and linked | Opens https://console.cloud.google.com/billing : reopen the account, or make a new one |

Steps:

1. Makes the project "AAM Backup <firm>", or uses the project you pick.
2. Links the billing account you pick, and checks that Google linked it.
3. Turns on the storage and iam services (waits and tries again by itself if Google is slow).
4. Makes the cloud storage: uniform access, public access blocked, versioning on, soft delete off, and the lifecycle rules of `docs/gcs_lifecycle.json` (P205).
5. Makes the service account (default `aam-backup`).
6. Gives it `Storage Object Admin` on THIS CLOUD STORAGE ONLY. It never gives a role on the project.
7. Makes a JSON key and saves it (default: the folder of `AAMCloudSetup.exe`, that is the kit folder: `<firm>-aam-key.json`) so that only your Windows user can read it.
8. Checks with the new key, as AAM Backup uses it: list, write a small test file, read it, delete it.
9. **E-mail step** (optional, default yes), see section 2.

At the end it prints the values for the AAM Backup installer (cloud storage name, folder inside the cloud storage, key file path) saves `<firm>-aam-setup-summary.txt` next to the key, and writes `AAM Cloud values.txt` there too. The installer reads that file and fills its boxes (P304, `FIELD_NAMES.md`). The values file has the same labels as the installer boxes and no secrets: the app password line is a comment. The summary has no secrets (also no app password). The tool never prints or logs the key, the app password or the sign-in tokens. Tokens stay in memory.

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

Options: `-dry-run` (print the plan only: no sign-in, no change), `-yes` (take every default; no e-mail step), `-firm "<name>"`, `-out <folder>`, `-no-mail` (skip the e-mail step), `-oauth-client <file>` (use this client file instead of the built-in client), `-client-id` and `-client-secret`, `-problems` (print the table of known problems; with `-html` as HTML rows), `-check` (no network: prints `Sign-in ID: built in (client id ends ...xxxx)` and exits 0, or `Sign-in ID: missing` / `Sign-in ID: DUMMY test ID` and exits 1; `0 - CHECK THIS KIT.cmd` uses it).

## 2. The e-mail step (Gmail app password)

AAM Backup sends alerts and reports through Gmail with an **app password** (16 letters that Google makes for one program). After the key step the tool offers to make and test it. Default: yes.

1. **Sender.** The tool explains the choice: alerts from the client's own Gmail, or from a **separate sender Gmail** (recommended). Reason: when the owner of a Gmail changes the Google password, Google cancels its app passwords and the alerts stop. A sender Gmail that only AAM Backup uses is not touched when the client changes their own password.
2. **2-Step Verification.** The tool asks if it is on. If not, it opens https://myaccount.google.com/signinoptions/two-step-verification and says the code goes to the phone of the Gmail owner (for the client's Gmail: the client's phone). For a separate sender Gmail the tool first opens Google's "add account" page, so the person signs in with the sender Gmail in the same private window.
3. **App password.** The tool opens https://myaccount.google.com/apppasswords and says: name it "AAM Backup", press Create, copy the 16 letters. The person pastes them into the tool (nothing shows on the screen). Spaces do not matter. A text that is not 16 letters is refused with a fix line.
4. **SMTP test.** The tool logs in to smtp.gmail.com port 587 (STARTTLS, PLAIN login) and sends a test e-mail "AAM Cloud Setup test email" to an address that the person types (default: the sender Gmail). It shows Passed or Failed with a plain fix (wrong or cancelled app password, 2-Step Verification off, port 587 blocked, address refused). On Failed the person can try again, paste the password again, or skip.
5. **The password is not saved.** It is not in the summary file and not in any file. The tool prints it once, masked except the last 4 letters, and offers to copy it to the clipboard (default yes) so it can be pasted in the installer. The tool uses the Windows clipboard API, not `clip.exe`, and sets the marks `ExcludeClipboardContentFromMonitorProcessing`, `CanIncludeInClipboardHistory` (0) and `CanUploadToCloudClipboard` (0), so the password stays out of the clipboard history and the cloud clipboard. At the end it says "Paste it in the installer, then press Enter here to clear the clipboard." It clears the clipboard on Enter, on Ctrl+C and on exit, but only if the clipboard still holds the password. Run the tool on the main server, so the clipboard is there. The installer fills the rest (see `AAM Cloud values.txt`): Email Server page = Gmail; Email Account page = the Gmail address and the app password, Sender Address empty; Email Recipients page = the alert addresses, then Send Test Email.

**Why there is no answers file.** The installer can read an answers file only as the whole first install (`/ANSWERS=<file>`: the wizard pages are skipped, and the file must have every first-install answer, such as the firm name, the source folder and the Admin password; `aam.exe` deletes the file after reading it). Cloud Setup does not know those answers, so a partial file would be refused. A file with a plain password is also not wanted on the PC. So the e-mail password is typed (or pasted) in the installer.

## 3. One-time set-up of the OAuth client (the owner does this once, in OUR support Google project)

The tool needs an OAuth client so that the client can sign in. The client ID and secret are NOT in the repo. They are put INTO the exe when the kit is built.

1. Open https://console.cloud.google.com signed in as the support account. Use (or make) a support project, for example "AAM Support Tools".
2. In that project open APIs and Services, then Library. Enable these five APIs. The tool's calls are counted on this project, so they must be on here:
   - Cloud Resource Manager API
   - Cloud Billing API
   - Service Usage API
   - Identity and Access Management (IAM) API
   - Cloud Storage JSON API (Google Cloud Storage JSON API)
3. Open APIs and Services, then OAuth consent screen (Google Auth Platform, Branding and Audience). User type: **External**. App name "AAM Cloud Setup", support e-mail and developer e-mail: our address. Add the scope `https://www.googleapis.com/auth/cloud-platform`.
4. **Publishing status: set it to "In production" (recommended).** Under Audience press **Publish app**. The app stays *unverified*, but then **client Gmail accounts do NOT need to be added as test users first**. An unverified app in production can have up to 100 users; Google shows the "Google hasn't verified this app" warning (Advanced, Go to AAM Cloud Setup (unsafe)). The tool is run by support, not published to the public, so verification is not needed.
   The other option is to keep the status **Testing**. Then only listed accounts can sign in: add each client's Gmail under Audience, Test users, BEFORE the session (up to 100 users). A Gmail that is not listed gets "Access blocked: AAM Cloud Setup has not completed the Google verification process", and Google ends the sign-in after 7 days. This list was a hiccup on site, so use "In production".
5. Open Clients (Credentials), then Create client. Type: **Desktop app**. Name "AAM Cloud Setup". Download the JSON.
6. Save the JSON as `tools\cloudsetup\oauth_client.json`. It is not in git (`tools/cloudsetup/.gitignore`). Then build the kit (section 4). The build embeds the client in `AAMCloudSetup.exe` and **fails with a clear message when the file is missing**. The secret belongs to a public-type (Desktop) client: it only starts a sign-in, it does not give access. Still, treat the exe like a normal internal tool.

After the session, the client can remove the access at https://myaccount.google.com/permissions.

## 4. Build the program and the kit

- Only the program: `tools\cloudsetup\build.ps1` (reads `tools\cloudsetup\oauth_client.json`; `-OAuthClient <file>` for another file; `-OutDir <folder>`). `-NoEmbed` makes a developer build without a client: never use it for the kit.
- The whole kit: `tools\build.ps1 -Version <v> -Installer`, then `tools\support_kit\build_kit.ps1 -Version <v>`. The result is `dist\AAM_Support_Kit_<v>\` and a `.zip`. See START HERE.html in the kit.
- The build refuses a test (dummy) OAuth client: a client_id that does not end in `.apps.googleusercontent.com` or that has "dummy" in it. `-AllowDummy` builds it for tests only; START HERE then says TEST KIT and `0 - CHECK THIS KIT.cmd` says NOT READY. The build also refuses when `SITE_PROBLEM_CARD.md` is not what the sources make (run `tools\support_kit\make_problem_card.ps1`).
- Then run `0 - CHECK THIS KIT.cmd` in the kit: it must end with KIT IS READY. The one-time home rehearsal is OWNER_REHEARSAL.md.

## 5. How to run it with the client

Before: the client has a Google account (Gmail) with a card ready, and the client's phone is nearby (BEFORE_YOU_INSTALL.md, the first section). The PC has Chrome or Edge.

1. Double-click `1 - Run AAM Cloud Setup.cmd` in the kit folder (or run `AAMCloudSetup.exe`). Optional: run `AAMCloudSetup.exe -dry-run` first and read the plan with the client.
2. A private browser window opens (Chrome Incognito, or Edge InPrivate) on the Google sign-in page. Sign in with the client's Gmail: the client types the password, or you type it if the client gave it to you (owner decision P299). Then accept the warning: Advanced, Go to AAM Cloud Setup (unsafe), Continue, Allow (leave every box ticked).
   - If Google asks for a code or a phone check ("Verify it's you"), it goes to the client's phone.
   - The private window keeps nothing: close it after the run and the client is signed out of this PC. The tool keeps the sign-in only in memory and never sees or stores the password.
3. If a check fails (Terms of Service, billing), the tool opens the Google page in the same window. Do what the line says, then press Enter in the tool.
4. Answer the questions. Press Enter to take a default. Read the plan, then answer yes.
5. Wait for READY. Write the three installer values into the install checklist or keep the summary file.
6. Do the e-mail step (section 2).
7. The key file and `AAM Cloud values.txt` must be in the kit folder on the main server, next to the installer. If Cloud Setup ran on another PC (or the key went to the fallback folder `Desktop\AAM Kit Output`), copy BOTH files into the AAM Support Kit folder on the main server; the final screen says so. Any folder or drive works: the installer looks for the key by its file name next to itself, not by the path Cloud Setup saw (P305). After the install, delete `AAM NAS values.txt`, `AAM Cloud values.txt`, the key file, the setup summary (`<firm>-aam-setup-summary.txt`) and `NAS Prepare.log` from the kit folder (on the server and on the pen drive), and clear the clipboard. `CLEAN UP.cmd` in the kit folder does this after a Y/N question. An old values file must not reach the next client. Keep the one backup copy of the key file in the folder `AAM Keys (keep safe)` on the support pen drive, OUTSIDE the kit folder: CLEAN UP.cmd never touches that folder. (The installer keeps the key encrypted.)
8. If the client gave you the password: give the account back. Tell the client the setup is done and ask them to change the password. (This cancels app passwords made with that Gmail: this is why a separate sender Gmail is recommended.)

If the run stops, read the message, fix the cause and run the tool again with the same answers. It uses what is already there and does not make duplicates. One exception: every full run makes a **new key**. The old key stays valid until you delete it (Google Cloud console, IAM and Admin, Service Accounts, the service account, Keys).

## 6. If a step fails

The tool prints a "Fix:" line itself. The table of known problems is in the program (`AAMCloudSetup.exe -problems`) and is copied into START HERE.html. The main ones:

| Message or sign | Cause | What the tool does, or what to do |
|---|---|---|
| Terms of Service not accepted | A new Google account must accept the Google Cloud terms | Opens https://console.cloud.google.com/ and waits for Enter |
| No billing account, or the account is closed | The client has no (open) billing account | Opens the billing page and waits for Enter |
| "...API has not been used" | Google is turning a service on, or an API is off in OUR support project (section 3, step 2) | Waits and tries again by itself (up to 1 minute). If it keeps failing, turn the API on in the support project. |
| The cloud storage name is used by someone else | Names are unique in the world | Asks for a new name (suggests one) |
| The project ID is used by someone else | Same | Asks for a new ID |
| Permission denied (403) | Wrong Google account, or not the owner | Stops. Close the private window, run again, sign in with the client's own Gmail. |
| "Request had insufficient authentication scopes" | A permission box was not ticked at sign-in | Stops. Run again and press Allow with every box ticked. |
| "Your Google organization blocks service account keys" | Organization policy `iam.disableServiceAccountKeyCreation` (Workspace) | Stops. The project, cloud storage, service account and role stay. Ask the Google administrator to set "Disable service account key creation" to Not enforced for the project. Run again: it only makes the key. A personal Gmail has no such policy. |
| Another organization policy | Workspace policy | Stops. Ask the Google administrator, or use a personal Gmail. |
| "Maximum number of keys" | The service account has 10 keys | Opens the service accounts page: delete old keys, press Enter |
| The cloud storage exists in another location | A location cannot change | Use the same location, or another name |
| Key file: "the file could not be saved" | The folder is not writable | Cloud Setup tests the output folder before the sign-in with a probe file (same ACL path as the key) and asks for another folder (default `%USERPROFILE%\Desktop\AAM Kit Output`). If saving still fails after Google made the key, the tool deletes that key in Google again and says so; if that delete fails too, delete it in the Keys tab |
| Check with the new key fails | The key or the role is not yet known everywhere | The tool waits and tries again. If it keeps failing, do not install. Keep the message and tell development. |
| No internet, or `googleapis.com` unreachable | Network, proxy, firewall | Waits and tries again. Check the internet and port 443. |
| "Access blocked" / "has not completed the Google verification" in the browser | The support app is in Testing mode and the Gmail is not a test user | Set the app to In production (section 3, step 4), or add the Gmail as a test user. |
| "Sign-in stopped: access_denied" | The client pressed Cancel | Run again and press Allow |
| E-mail test: login refused | App password wrong or cancelled, 2-Step Verification off, or the Google password was changed after the app password was made | Make a new app password; paste it again |
| No Chrome and no Edge | The PC has neither | Run the tool on a PC that has Chrome or Edge, or install Microsoft Edge |

The summary file says NOT READY when a step failed. Do not install AAM Backup until it says READY.

## 7. Delete everything again (a test client)

Use this only for a test account.

1. Easiest: delete the project. Google Cloud console, IAM and Admin, Settings, Shut down. Or `gcloud projects delete <project-id>`. Google keeps it 30 days, then removes the cloud storage, the service account and the keys. Billing stops with the project.
2. Without deleting the project, in this order:
   - Delete the cloud storage and ALL versions: `gcloud storage rm --recursive --all-versions gs://<name>` and then `gcloud storage buckets delete gs://<name>`.
   - Delete the service account: IAM and Admin, Service Accounts, select, Delete (its keys go with it).
3. Delete the key file and the summary from the PC.
4. Remove the app access at https://myaccount.google.com/permissions and, if the app is in Testing mode, remove the account from the test users.
5. Cancel the app password: https://myaccount.google.com/apppasswords.
6. A re-run of the tool then starts clean (it makes a new project, unless you pick the old one).

## 8. Tests

Run from `tools/cloudsetup/`: `go vet ./...` and `go test ./...`. The tests use fake Google calls and a fake mail server: names, the lifecycle (equal to `docs/gcs_lifecycle.json`), input checks, the step order, re-runs, failures, the checks before any change (Terms of Service, billing), the table of known problems, the e-mail step, the built-in OAuth client and the browser search. They never call real Google. The first live run is done by the owner, signed in.
