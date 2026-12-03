# Decisions P164–P186: implementation status (2026-12-04)

The statuses below come from the builders' reports and from code reading. Each merged piece passed build, vet and the full test suite. **Proven on the trial box: almost nothing yet.** Only the experiments (track-renames on NAS and GCS, VSS writers, NAS flag tuning) ran there; no product feature from this list has run on Server 2016.

The source drive is already selectable: it is set by `source.path` in config and can be changed later (P123). The doctor's shadow-storage check reads the configured source drive, not a fixed letter. FY-11 is built: `schedule.PassOrder` rotates the order of the years each night, so the audit row that called it fixed was wrong.

- "Merged" means it is in `aam-rclone-go` and passed build, vet and the full test suite.
- "Branch" means it is built and tested on a builder branch but not merged yet.
- "Trial box" means it was proven on the Windows Server 2016 trial box.

| Decision | What | Status |
|---|---|---|
| P164 | Mail policy: one mail per incident; critical reminders every 7 days | Merged |
| P165 | Destination off or manual-only | Merged |
| P166 | Clock verdict (all servers) | The pure verdict is merged. A builder is wiring it into the runs. |
| P168 | The real target is a production domain controller | Context; no code |
| P169, P176 | Archive bulk upload design | Superseded by P178 (manual, outside the program) |
| P170 | Two year folders from 1 January; rename tracking | Rename tracking merged; 1 January on a branch (P181) |
| P171 | Domain controller: never change the time; mail if more than 5 min off; pause if behind or more than 1 h off | The verdict is merged. A builder is wiring it. |
| P172 | Read-only follow-up survey | Script committed (`tools/survey/aam_survey2.ps1`). Waiting for the client. |
| P173 | Fresh first upload, no migration | Nothing to build |
| P174 | `--track-renames` on NAS and GCS, no `--check-first` | Merged. GCS renames on the trial box; the deletion count no longer counts renames (merged). The real GCS log line still needs confirming. |
| P175 | Shadow storage on another drive at install; live-drive retry when the snapshot is lost | Retry merged (Proof 11 on the trial box still to do). The install step is manual and not yet in RUNBOOK. |
| P177 | First upload is one separate run | Not in RUNBOOK |
| P178 | Archive is manual; only the year folders are handled; everything else untouched | Maintenance leaves `Archive` untouched (branch test). Files outside year folders are ignored. |
| P179 | Nothing deleted for a finished year | Merged tests: a retired year is never touched |
| P180 | Wording and settings standardisation | After the year work |
| P181 | Next year active from 1 January | Branch (default `01-01`). A saved `config.toml` keeps `12-31`, which matters for trial-box configs. |
| P182 | Reuse a matching folder, else create in the client's style | **Partly.** Creation is done on a branch. Runs still read only `FYyy-yy`, so with `FY 26-27` every pass fails. The folder-resolution builder is next. |
| P183 | Switched-off destination: one email, approval to close faults, greyed "Off since", monthly lines | A builder is running. |
| P184 | Odd names: one mail per year folder | Merged |
| P184 | Weekly check skips odd names | **Proposed, not decided by the owner.** A builder is running. |
| P184 | An extended deadline ends at 06:00 | **Proposed, not decided by the owner.** Merged (it applies to any deadline). |
| P183 | A queued run does not start when the destination is switched off | **Proposed, not decided by the owner** (inferred from P165). A builder is running. |
| P84 | Final backup includes a full comparison | Branch `fy-final-fullcheck`. It does not yet cover the 1 May path in `maint/fyactions.go`, which can still retire without a clean comparison. An empty old year currently counts as clean, and P185 changes that. |
| P84 | Last chance ends 06:00 on 1 May | Merged |
| P185 | An empty old year at its final backup: mail and ask | New; not built |
| P186 | Final comparison not finished: the night is SUCCESS, the year stays open, retried; held after the deadline | Branch (matches) |
| P78, P117, FY-4, P139, FY-11 | Stop on a renamed backed-up folder; remembered name; two folders; older years; alternating order | Not built. FY-11: the final-compare builder reports `schedule.PassOrder` already rotates the order each night. This needs checking. |
