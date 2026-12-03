# Upgrade & Rollback Runbook

## In-Place Upgrade
1. Run the new installer (or `aam.exe install --upgrade --new-bin <dir>`).
2. `aam` writes `Root\run\maintenance.flag`, waits if a backup is running (`--quiet` waits safely), stops `AamBackup`, saves `aam.exe.prev`, `rclone.exe.prev`, and `config.toml.bak`, swaps in the new binaries, re-applies ACLs/service/task without resetting the service account password, and starts `AamBackup`.

## Rollback
1. Run `aam.exe rollback` as Administrator.
2. `aam` stops `AamBackup`, restores `aam.exe.prev` and `rclone.exe.prev`, and restores `config.toml.bak` only if `schema_version` changed.
3. If the old binary refuses the database because a forward schema migration ran (exit 6 / Event Log 191):
   - Stop `AamBackup` (`sc stop AamBackup`).
   - Copy the matching pre-upgrade backup `Root\db\aam.pre-<NNN>.db` over `Root\db\aam.db`.
   - Start `AamBackup` (`sc start AamBackup`).
