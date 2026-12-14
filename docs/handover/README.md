# AAM Backup 2.1.1: Hand-Over Documents

Three short documents for the people who install and use AAM Backup 2.1.1.

| Document | Read it | Who gets it |
|---|---|---|
| [BEFORE_YOU_INSTALL.md](BEFORE_YOU_INSTALL.md) | Before the install. What to prepare: Google Cloud, email, NAS, source folder, recipients, logins. It has a checklist to fill in. | Beta testers and the client |
| [INSTALL_AND_FIRST_DAY.md](INSTALL_AND_FIRST_DAY.md) | On install day. The install pages, what each test button proves, the checks after the install, how to change settings and how to upgrade. | Beta testers and the client |
| [CLOUD_SETUP_TOOL.md](CLOUD_SETUP_TOOL.md) | Before the install, for support. How to run AAM Cloud Setup, which prepares the client's Google Cloud, and the one-time OAuth set-up. | Support only |
| [DAILY_USE_AND_PROBLEMS.md](DAILY_USE_AND_PROBLEMS.md) | Every day. The dashboard, the emails, the problems that need a person, restore, reports and who to call. | Beta testers and the client |

## Who gets them, and when (P293)

- **Beta testers:** after 3 clean nights of 2.1.1 on the trial box. Give them all three documents. Ask them to tell us where a document and the program disagree.
- **The client:** after 14 clean nights. Give them all three documents, with the support contact filled in (DAILY_USE_AND_PROBLEMS.md, section 6).

A fault found in the nights is fixed and released as 2.1.2. The night count then starts again. Change these documents too if the fix changes a screen or a text.

## Not proven yet (as of 2026-12-14)

- The smallest Google role for the service account (Proof 7). The tested role is Storage Object Admin on the bucket.
- Wake-on-LAN and remote NAS shutdown on real hardware.
- Restore, Defender, scale and domain-controller tests: they run now on the trial box (P294).
