package store

// The upgrade path of sign-in from the settings hashes to the users table (P281).
//
// A program from before named accounts (also an older program after a rollback) writes only the settings
// admin_hash and viewer_hash. Every user change of this program writes users and those settings together, so a
// settings value that no user holds was written by an older program and is the newer one. This program never
// writes a hash to settings alone, so a newer user password is never overwritten, and a second run finds nothing.

import (
	"context"
	"errors"
	"strconv"
)

// reconcileActorName is the actor of the audit rows that ReconcileSharedLogins writes.
const reconcileActorName = "upgrade"

// ReconcileSharedLogins copies the settings admin_hash and viewer_hash into the users table when an older
// program changed them, and reports whether it changed anything. It is safe to run at every start.
func (d *DB) ReconcileSharedLogins(ctx context.Context) (changed bool, err error) {
	by := Actor{Kind: ActorSystem, Name: reconcileActorName}
	err = d.Write(ctx, func(tx *Tx) error {
		changed = false
		a, err := tx.reconcileAdmin(ctx, by)
		if err != nil {
			return err
		}
		u, err := tx.reconcileViewer(ctx, by)
		if err != nil {
			return err
		}
		changed = a || u
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

func (tx *Tx) reconcileAdmin(ctx context.Context, by Actor) (bool, error) {
	hash, _, err := tx.GetSetting(ctx, KeyAdminHash)
	if err != nil || hash == "" {
		return false, err
	}
	admin, err := tx.ActiveAdmin(ctx)
	if errors.Is(err, ErrNotFound) {
		name, err := tx.freeName(ctx, DefaultAdminName)
		if err != nil {
			return false, err
		}
		_, err = tx.CreateUser(ctx, NewUser{Name: name, Role: RoleAdmin, Hash: hash}, by)
		return err == nil, err
	}
	if err != nil || admin.Hash == hash {
		return false, err
	}
	if err := tx.SetUserPassword(ctx, admin.ID, hash, false, by); err != nil {
		return false, err
	}
	return true, nil
}

// freeName is name, or name with a number when an active user has it.
func (tx *Tx) freeName(ctx context.Context, name string) (string, error) {
	candidate := name
	for i := 2; ; i++ {
		_, err := tx.UserByNameKey(ctx, candidate)
		if errors.Is(err, ErrNotFound) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = name + " " + strconv.Itoa(i)
	}
}

// defaultLogin returns the active user that stands for the old shared User login: the one the upgrade made,
// else the user named "User". ErrNotFound when there is neither.
func (tx *Tx) defaultLogin(ctx context.Context) (User, error) {
	u, err := scanUser(tx.tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users
		WHERE role = ? AND from_upgrade = 1 AND removed_at IS NULL ORDER BY id LIMIT 1`, RoleUser))
	if !errors.Is(err, ErrNotFound) {
		return u, err
	}
	u, err = tx.UserByNameKey(ctx, DefaultUserName)
	if err == nil && u.Role != RoleUser {
		return User{}, ErrNotFound
	}
	return u, err
}

func (tx *Tx) reconcileViewer(ctx context.Context, by Actor) (bool, error) {
	hash, present, err := tx.GetSetting(ctx, KeyViewerHash)
	if err != nil || !present {
		return false, err
	}
	if hash == "" {
		// The older program cleared the User password. Only a user that the upgrade made and that this program
		// never gave another password is removed: an empty value is also what RemoveUser leaves.
		u, err := scanUser(tx.tx.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users
			WHERE role = ? AND from_upgrade = 1 AND password_changed_at IS NULL AND removed_at IS NULL LIMIT 1`, RoleUser))
		if errors.Is(err, ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := tx.RemoveUser(ctx, u.ID, by); err != nil {
			return false, err
		}
		return true, nil
	}
	var holders int
	if err := tx.tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE hash = ? AND removed_at IS NULL`,
		hash).Scan(&holders); err != nil || holders > 0 {
		return false, err
	}
	u, err := tx.defaultLogin(ctx)
	if errors.Is(err, ErrNotFound) {
		name, err := tx.freeName(ctx, DefaultUserName)
		if err != nil {
			return false, err
		}
		_, err = tx.CreateUser(ctx, NewUser{Name: name, Role: RoleUser, Hash: hash}, by)
		return err == nil, err
	}
	if err != nil {
		return false, err
	}
	if err := tx.SetUserPassword(ctx, u.ID, hash, false, by); err != nil {
		return false, err
	}
	// SetUserPassword moves viewer_hash only when it held the user's old hash; it holds the new one already.
	return true, nil
}
