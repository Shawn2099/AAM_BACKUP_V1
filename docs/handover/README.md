# AAM Backup: Hand-Over Documents

The documents for the people who install, support and use AAM Backup (2.1.1 and later). The kit has them as offline HTML in its `Docs` folder.

| Document | Read it | Who gets it |
|---|---|---|
| [BEFORE_YOU_INSTALL.md](BEFORE_YOU_INSTALL.md) | Before the install. What to prepare: Google Cloud, email, NAS, source folder, recipients, logins. It has a checklist to fill in. | Beta testers and the client |
| [INSTALL_AND_FIRST_DAY.md](INSTALL_AND_FIRST_DAY.md) | On install day. The install pages, what each test button proves, the checks after the install, how to change settings and how to upgrade. | Beta testers and the client |
| [CLOUD_SETUP_TOOL.md](CLOUD_SETUP_TOOL.md) | Before the install, for support. How to run AAM Cloud Setup, which prepares the client's Google Cloud, and later visits: people, backup key, check and repair, budget alert. | Support only |
| [FIELD_NAMES.md](FIELD_NAMES.md) | Any time. The one table of field names: what the values files fill in the installer, and which Settings field changes it later. | Support |
| [OWNER_REHEARSAL.md](OWNER_REHEARSAL.md) | Once, before the first client visit. The home rehearsal of the whole visit, with tick boxes and the exact screen texts. | The owner (support) |
| [SITE_PROBLEM_CARD.md](SITE_PROBLEM_CARD.md) | On site, when something fails. Every error text of Cloud Setup, the NAS file and the installer with its fix. Made by `tools\support_kit\make_problem_card.ps1`: do not edit by hand. | Support |
| [DAILY_USE_AND_PROBLEMS.md](DAILY_USE_AND_PROBLEMS.md) | Every day. The dashboard, the emails, the problems that need a person, restore, reports and who to call. | Beta testers and the client |

## Who gets them, and when (P293)

- **Beta testers:** after 3 clean nights of 2.1.1 on the trial box. Give them BEFORE_YOU_INSTALL, INSTALL_AND_FIRST_DAY and DAILY_USE_AND_PROBLEMS. Ask them to tell us where a document and the program disagree.
- **The client:** after 14 clean nights. Give them the same three documents, with the support contact filled in (DAILY_USE_AND_PROBLEMS.md, section 6).

A fault found in the nights is fixed and released as 2.1.2. The night count then starts again. Change these documents too if the fix changes a screen or a text.

## Not proven yet (as of 2026-12-14)

- The smallest Google role for the service account (Proof 7). The tested role is Storage Object Admin on the cloud storage.
- Wake-on-LAN and remote NAS shutdown on real hardware.
- Restore, Defender, scale and domain-controller tests: they run now on the trial box (P294).

## The AAM Support Kit (P300)

On site there is no AI help and no searching. Support takes one folder, `AAM_Support_Kit_<version>`: the installer, `1 - Run AAM Cloud Setup.cmd` with `AAMCloudSetup.exe`, the `gcloud` folder (Google's gcloud zip, unchanged) with `gcloud - licence note.txt`, `3 - Install AAM Backup.cmd`, the `NAS` folder with the double-click NAS preparation, `START HERE.html` (the steps in order and the problem tables, offline), these documents as offline HTML in `Docs`, `0 - CHECK THIS KIT.cmd` (run it at home and on site: it must say KIT IS READY) `CLEAN UP.cmd` (run it after the install: it deletes the files of the client from the kit folder) and `SHA256SUMS.txt`. Build it with `tools\support_kit\build_kit.ps1 -Version <v>` (see CLOUD_SETUP_TOOL.md, section 6).
