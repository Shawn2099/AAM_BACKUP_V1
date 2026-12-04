# First manual backup on the trial box, both destinations, one after the other. Run ON THE BOX, elevated.
# Output: C:\v2trial\first_backup_<target>.out. Data is small, so a normal first run (no hand upload, P194 is for
# the big client) writes the destination marker itself.
$aam = 'C:\Program Files\AAM Backup\aam.exe'
foreach ($t in 'nas', 'cloud') {
    $out = "C:\v2trial\first_backup_$t.out"
    "$(Get-Date -Format s) start $t" | Set-Content $out
    & $aam run backup --target $t *>> $out
    "$(Get-Date -Format s) exit $LASTEXITCODE" | Add-Content $out
}
