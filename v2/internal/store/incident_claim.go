package store

import (
	"context"
	"time"

	"aam/internal/buildinfo"
)

// IncidentClaimTTL is how long a send claim protects an incident. It is longer than the longest send
// (mail.MailAttempts attempts of mail.SMTPTimeout plus mail.MailBackoff, about 5.5 minutes), so a live claim
// never expires during its own send, and short enough that the claim of a process that died does not hold
// the alert back for long.
const IncidentClaimTTL = 15 * time.Minute

// ClaimIncidentSend claims the open incident key for one mail by this process (A3, review finding C). The
// UPDATE succeeds only if, at that moment:
//   - the incident is still open;
//   - sends still equals wantSends, so no other process has mailed it since the caller read it;
//   - no other process holds a live claim: none, one that has expired (sending_until <= now), or one dated more
//     than ttl after now, which only a backward clock step can leave behind.
//
// It reports whether the claim was taken and returns the token to pass to ReleaseIncidentSend.
func (d *DB) ClaimIncidentSend(ctx context.Context, key string, wantSends int, now time.Time, ttl time.Duration) (bool, string, error) {
	if ttl <= 0 {
		ttl = IncidentClaimTTL
	}
	token := buildinfo.TS(now.Add(ttl))
	var claimed bool
	err := d.Write(ctx, func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, `
			UPDATE incidents SET sending_until = ?
			WHERE "key" = ? AND closed_at IS NULL AND sends = ?
			  AND (sending_until IS NULL OR sending_until = '' OR sending_until <= ? OR sending_until > ?)`,
			token, key, wantSends, buildinfo.TS(now), token)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		claimed = n > 0
		return err
	})
	if err != nil || !claimed {
		return false, "", err
	}
	return true, token, nil
}

// ClaimClosedIncidentSend is ClaimIncidentSend for an incident that is already closed: it lets one process at a
// time retry the RESOLVED mail that failed when the incident closed (R4-6).
func (d *DB) ClaimClosedIncidentSend(ctx context.Context, key string, wantSends int, now time.Time, ttl time.Duration) (bool, string, error) {
	if ttl <= 0 {
		ttl = IncidentClaimTTL
	}
	token := buildinfo.TS(now.Add(ttl))
	var claimed bool
	err := d.Write(ctx, func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, `
			UPDATE incidents SET sending_until = ?
			WHERE "key" = ? AND closed_at IS NOT NULL AND sends = ?
			  AND (sending_until IS NULL OR sending_until = '' OR sending_until <= ? OR sending_until > ?)`,
			token, key, wantSends, buildinfo.TS(now), token)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		claimed = n > 0
		return err
	})
	if err != nil || !claimed {
		return false, "", err
	}
	return true, token, nil
}

// ReleaseIncidentSend drops the claim token on key. A claim another process took after this one expired is
// left alone.
func (d *DB) ReleaseIncidentSend(ctx context.Context, key, token string) error {
	if token == "" {
		return nil
	}
	return d.Write(ctx, func(tx *Tx) error { return tx.ReleaseIncidentSend(ctx, key, token) })
}

// ReleaseIncidentSend is ReleaseIncidentSend inside tx.
func (tx *Tx) ReleaseIncidentSend(ctx context.Context, key, token string) error {
	if token == "" {
		return nil
	}
	_, err := tx.tx.ExecContext(ctx, `UPDATE incidents SET sending_until = NULL WHERE "key" = ? AND sending_until = ?`, key, token)
	return err
}
