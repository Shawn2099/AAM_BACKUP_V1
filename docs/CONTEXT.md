# Context: read this first

Background and working agreements, so they need not be repeated. Requirements are in `PRD.md`, owner decisions in `DECISIONS.md`, design in `ARCHITECTURE.md`, current state and known faults in `STATUS.md`. Last updated 2026-12-03.

## The client

- A chartered accountancy (CA) firm with clients in India and in the US.
- Indian work follows April to March; US work follows the calendar year. Staff save **everything inside the April–March `FY…` folders**, and will be trained to keep doing so. There are no separate calendar-year folders.
- January to March, both the current and the next FY folder are in use.
- The source drive is `E:` on a Windows Server 2016 machine, which is also a file share used from staff PCs.
- Use is mostly in the daytime; at night about nine times out of ten nobody is working. Tally being open at midnight is unlikely.
- About 200 GB per year; about 10 GB changes per day; under about 1 GB would change during a backup run (owner's estimates, not measured).
- The NAS is a second Windows server on the same network, normally switched off.
- Firm staff receive the mails and call us. We support by remote desktop. The client owns the bucket and the mail account.

The client is the first use case. **The application must work on any supported server** (P64).

## The product

- Core first: automatic backup to NAS and cloud, and the year rollover. It must work every time, and later parts are built on it.
- It should resolve most problems itself.
- Use existing libraries and tools; do not reinvent them (P81).
- The owner prefers simple designs. A mechanism is added only when it is shown to be worth its cost and to work.

## Open files

The first idea was no VSS: a locked file is picked up by a later night. Decided 2026-12-03: use VSS with the drive itself as fallback (P69), and skip whatever still cannot be read (P70).

## Working agreements

- Agree requirements and architecture before changing code.
- Prove behaviour by experiment or a verified source; say what is unproven.
- Use subagents when the owner asks, for example for experiments.
- Replies: plain, short, with a recommendation.
- Commit when the owner asks. Branch and author rules are in `../AGENTS.md`.

## Test machines

- Trial box: Windows Server 2016, reached with `ssh innoviztawinserver2016`. `E:` and `F:` are empty test drives.
- It runs an AAM backup service. **Never touch `C:\AAMBackup`** or that service. Experiments stay in `aam_lab` folders and clean up after themselves.
- We have **no access to the client's server**. No second machine for NAS wake and shutdown tests yet (P63).
- Experiment reports are in `experiments/`. The locked-file and VSS experiments finished on 2026-12-03 and the box was cleaned up.

## Where things stand

- Requirements at draft 10. Architecture needs revising for P69 to P76 once the experiments finish.
- Still ideating: no build yet.
- Running: locked-file and VSS experiments on the trial box (`experiments/2026-12-03_locks_vss.md`).
- No program code has been changed since the review.

## Still to be settled

- VSS details (space, failure behaviour, leftovers), from the experiment report.
- The 7-hour window against today's 10 hours of run-time limits; set during the build.

## To be checked when we can

- NAS wake, shutdown and connection on real servers (an unresolved Windows error 1312 was seen before).
- Free space and existing Windows snapshots on the client's server.
- Office upload speed, which decides how long the first upload takes.
