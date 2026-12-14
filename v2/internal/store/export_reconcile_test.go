package store

import "context"

// MarkFromUpgradeForTest makes a user row look like one that migration 006 copied.
func (d *DB) MarkFromUpgradeForTest(ctx context.Context, nameKey string) error {
	return d.Write(ctx, func(tx *Tx) error {
		_, err := tx.tx.ExecContext(ctx,
			`UPDATE users SET from_upgrade = 1, password_changed_at = NULL WHERE name_key = ?`, nameKey)
		return err
	})
}
