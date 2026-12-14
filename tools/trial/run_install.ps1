# Silent install on the trial box (run ON THE BOX, elevated): the answers file must exist already
# (make_answers_on_box.ps1). Captures the setup log and the installer's exit code; aam.exe deletes the answers file.
$ErrorActionPreference = 'Stop'
$log = 'C:\v2trial\setup.log'
$p = Start-Process -FilePath 'C:\v2trial_stage\AAMBackupSetup-2.0.0.exe' -Wait -PassThru -ArgumentList @(
    '/VERYSILENT', '/SUPPRESSMSGBOXES', '/ANSWERS=C:\v2trial_secure\answers.json', "/LOG=$log")
"installer exit code: $($p.ExitCode)"
"answers file left behind: $(Test-Path C:\v2trial_secure\answers.json)"
