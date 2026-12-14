# AAM Cloud Setup (support tool)

AAM Cloud Setup prepares a client's Google Cloud for AAM Backup. Support runs it, signed in as the CLIENT's Google account. It is a separate program (P297). AAM Backup does not include it and uses no Google SDK: AAM Backup talks to the bucket only through rclone with the key file.

Program: `tools/cloudsetup/dist/AAMCloudSetup.exe`. Build it with `tools\cloudsetup\build.ps1`. Source and tests: `tools/cloudsetup/` (its own Go module).

## 1. What it does

Each client has one Google account, one firm and one bucket. The tool asks questions (every answer has a default: press Enter), then does these steps. Each step shows Passed or Failed. Each step is safe to run again.

1. Makes the project "AAM Backup <firm>", or uses the project you pick.
2. Links the billing account you pick.
3. Turns on the storage and iam services.
4. Makes the bucket: uniform access, public access blocked, versioning on, soft delete off, and the lifecycle rules of `docs/gcs_lifecycle.json` (P205).
5. Makes the service account (default `aam-backup`).
6. Gives it `Storage Object Admin` on THIS BUCKET ONLY. It never gives a role on the project.
7. Makes a JSON key and saves it (default `Desktop\<firm>-aam-key.json`) so that only your Windows user can read it.
8. Checks with the new key, as AAM Backup uses it: list, write a small test file, read it, delete it.

At the end it prints the values for the AAM Backup installer (bucket name, folder in the bucket, key file path) and saves `<firm>-aam-setup-summary.txt` next to the key. The summary has no secrets. The tool never prints or logs the key or the sign-in tokens. Tokens stay in memory.

Questions and defaults:

| Question | Default |
|---|---|
| Firm name | none (type it) |
| Project | make a new one, "AAM Backup <firm>" |
| Billing account | the first in the list |
| Location | asia-south1 (Mumbai); also asia-south2, asia-southeast1, europe-west1, us-central1, or type one |
| Bucket name | `<firm>-aam-backup-<6 letters or digits>` (checked against the naming rules and for a free name) |
| Folder inside the bucket (the `cloud.prefix` of AAM Backup) | empty. The FY folders are then at the bucket root. |
| Old versions to Coldline after | 1 day |
| Newer versions to keep | 2 |
| Delete old versions after | 92 days |
| Archive after | 365 days |
| Stop unfinished uploads after | 7 days |
| Service account name | aam-backup |
| Key file | `Desktop\<firm>-aam-key.json` |

Options: `-dry-run` (print the plan only: no sign-in, no change), `-yes` (take every default), `-firm "<name>"`, `-out <folder>`, `-oauth-client <file>`, `-client-id` and `-client-secret` (instead of the file).

## 2. One-time set-up of the OAuth client (we do this once, in OUR support Google project)

The tool needs an OAuth client so that the client can sign in. The client ID and secret are NOT in the repo. Keep them on the support PC only.

1. Open https://console.cloud.google.com signed in as the support account. Use (or make) a support project, for example "AAM Support Tools".
2. In that project open APIs and Services, then Library. Enable these five APIs. The tool's calls are counted on this project, so they must be on here:
   - Cloud Resource Manager API
   - Cloud Billing API
   - Service Usage API
   - Identity and Access Management (IAM) API
   - Cloud Storage JSON API (Google Cloud Storage JSON API)
3. Open APIs and Services, then OAuth consent screen (Google Auth Platform, Branding and Audience). User type: **External**. App name "AAM Cloud Setup", support e-mail and developer e-mail: our address. Add the scope `https://www.googleapis.com/auth/cloud-platform`. Keep the publishing status **Testing**.
4. **Test users.** While the app is in Testing, only listed accounts can sign in. Add the client's Gmail address under Audience, Test users, BEFORE the session (up to 100 users). A user that is not listed gets "Access blocked: AAM Cloud Setup has not completed the Google verification process".
5. Open Clients (Credentials), then Create client. Type: **Desktop app**. Name "AAM Cloud Setup". Download the JSON.
6. Save the JSON as `oauth_client.json` next to `AAMCloudSetup.exe`. Do not commit it. (`tools/cloudsetup/.gitignore` ignores it.) Treat the secret as a normal secret, but it is the secret of a public-type client: it only starts a sign-in, it does not give access.

"Unverified app" warning: the app stays unverified, so Google shows "Google hasn't verified this app" when the client signs in. This is expected. Tell the client first. They press **Advanced**, then **Go to AAM Cloud Setup (unsafe)**, then **Continue** on the permission screen. In Testing mode Google ends the sign-in after 7 days; that does not matter because the tool signs in again each time.

After the session, the client can remove the access at https://myaccount.google.com/permissions. Remove the client from the test users when the work is done.

## 3. How to run it with the client

Before: the client has a Google account (Gmail) with a billing account (BEFORE_YOU_INSTALL.md, section 3). The account is a test user (section 2, step 4). The PC has a browser.

1. Copy `AAMCloudSetup.exe` and `oauth_client.json` to a folder on your PC (the one you use for the session, not the client's server).
2. Optional: run `AAMCloudSetup.exe -dry-run` first and read the plan with the client.
3. Run `AAMCloudSetup.exe`. A private browser window opens (Chrome Incognito, or Edge InPrivate if Chrome is not installed) on the Google sign-in page. Sign in with the client's Gmail and password: the client types them, or you type them if the client gave them to you (owner decision P299). Then accept the warning (section 2): Advanced, Go to AAM Cloud Setup, Continue, Allow.
   - If Google asks for a code or a phone check ("Verify it's you"), it goes to the client's phone. Have the client on the phone during this step.
   - The private window keeps nothing: close it after READY and the client is signed out of your PC. The tool keeps the sign-in only in memory and never sees or stores the password.
4. Answer the questions. Press Enter to take a default. Read the plan, then answer yes.
5. Wait for READY. Write the three installer values into the install checklist (BEFORE_YOU_INSTALL.md, section 8 rows 7 and 8) or keep the summary file.
6. Copy the key file to the main server for the install. Keep a copy on the support pen drive. Delete the other copies. After the install, delete the key file from the main server (the installer keeps it encrypted).
7. If the client gave you the password: give the account back. Tell the client the setup is done and ask them to change the password.

If the run stops, read the message, fix the cause and run the tool again with the same answers. It uses what is already there and does not make duplicates. One exception: every full run makes a **new key**. The old key stays valid until you delete it (Google Cloud console, IAM and Admin, Service Accounts, the service account, Keys).

## 4. If a step fails

| Message | Cause | What to do |
|---|---|---|
| "I cannot read the OAuth client" | `oauth_client.json` is not next to the exe | Do section 2 or use `-oauth-client` |
| "Access blocked" / "has not completed the Google verification" in the browser | The client's account is not a test user | Add it under Audience, Test users in the support project. Try again. |
| "Sign-in stopped: access_denied" | The client pressed Cancel or did not accept | Run again and accept |
| "There is no billing account that you can use" | The account has no billing | Add billing in https://console.cloud.google.com/billing, then run again |
| Project: "already used by another account" | The project ID is taken | Run again and type another ID |
| Billing: "does not have the right" | The account does not own the billing account or has no Billing Account User role | Sign in as the billing owner, or ask them to add the role |
| "...API has not been used" or "Enable it in the SUPPORT project" | An API of section 2 step 2 is off in our support project | Enable it there. Run again. |
| Services or Bucket fails at first, then passes | Google needs some seconds after billing or services start. The tool waits and tries again (12 times, 5 seconds apart). | Nothing. If it still fails, wait 2 minutes and run again. |
| Bucket: "already used" | Another account owns the name | Run again and type another name |
| Bucket: "exists in <location>, not in <location>" | A bucket location cannot change | Use the same location, or another bucket name |
| **Key file: "Your Google organization blocks service account keys"** | Organization policy `iam.disableServiceAccountKeyCreation` is enforced (some Workspace organizations) | The project, bucket, service account and role are done and stay. Ask the client's Google administrator (role Organization Policy Administrator) to set "Disable service account key creation" to Not enforced for this project. Then run the tool again: it only makes the key. A personal Gmail has no such policy. |
| Key file: "the file could not be saved" | The folder is not writable | The new key is lost. Delete it (Keys tab), choose another folder, run again |
| Check with the new key fails | The key or the role was not yet known everywhere, or a role is missing | Wait 1 minute, run again. If it keeps failing, do not install. Keep the message and tell development. |
| Check: "list" fails with 403 | The role is not on the bucket | Run again (step 6 repeats). Check the bucket's Permissions tab. |

The summary file says NOT READY when a step failed. Do not install AAM Backup until it says READY.

## 5. Delete everything again (a test client)

Use this only for a test account.

1. Easiest: delete the project. Google Cloud console, IAM and Admin, Settings, Shut down. Or `gcloud projects delete <project-id>`. Google keeps it 30 days, then removes the bucket, the service account and the keys. Billing stops with the project.
2. Without deleting the project, in this order:
   - Delete the bucket and ALL versions: `gcloud storage rm --recursive --all-versions gs://<bucket>` and then `gcloud storage buckets delete gs://<bucket>`.
   - Delete the service account: IAM and Admin, Service Accounts, select, Delete (its keys go with it).
3. Delete the key file and the summary from the PC.
4. Remove the app access at https://myaccount.google.com/permissions and remove the account from the test users.
5. A re-run of the tool then starts clean (it makes a new project, unless you pick the old one).

## 6. Tests

Run from `tools/cloudsetup/`: `go vet ./...` and `go test ./...`. The tests use fake Google calls: names, the lifecycle (equal to `docs/gcs_lifecycle.json`), input checks, the step order, re-runs, and failures. They never call real Google. The first live run is done by the owner, signed in.
