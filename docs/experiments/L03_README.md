# L03: spring rollover lane (local stand-ins)

Scenario `v2/internal/sim/scenarios/L03_spring_rollover.toml`: 35 lab days, Monday 29 March to Sunday 2 May 2027, year mode, L01 schedules (NAS 21:30, cloud 23:30), box-local NAS and bucket stand-ins (no real share, no `-NasSecretDpapi`), small data. The expected behaviour per date is in the scenario's header comment and its `[[expectations]]`.

Box launch (on the trial box, elevated, detached; the launcher holds the lab clock for the real install's 23:00 night). Copy the scenario and kit as for L20, then:

```powershell
$cmd = 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File C:\aam_labkit_L03\box_lane_l20.ps1 -Kit C:\aam_labkit_L03 -Scenario L03_spring_rollover.toml'
Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{ CommandLine = $cmd; CurrentDirectory = 'C:\aam_labkit_L03' }
```

Lane folder `C:\aam_sim\L03`, status `launcher\L03_spring_rollover_status.txt`, day table `results\daytable.md`. Pause, stop and resume work as in `L20_README.md`. Not run yet.

Open questions (not decided by the documents; the lane plays the behaviour of the code):

1. An FY26-27 edit after the night of 1 April is never backed up (retired, P13, no mail). The harness judge has no retired-year rule, so such an edit is not played. A judge rule is needed to test it.
2. The 30 April deadline (P84, P218) is not reached in this lane because the final backup is clean on 1 April. A variant with the old year's final failing (NAS unreachable from 1 April) would exercise the hold on 2 May.

Known, accepted (owner 2026-12-05): a Tally session held overnight from 31 March when 1 April is not a working day, or a `tally_overnight` event on 1 April, can lock old-year files over the final backup. No current lane hits it.
