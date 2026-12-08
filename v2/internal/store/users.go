package store

// Dashboard users (table users, migration 006): exactly one Admin and any number of named Users. Every change
// writes its audit row in the same transaction.
//
// The dashboard signs people in with this table (P282). The settings admin_hash and viewer_hash of older
// programs are still kept in step here, so that a rollback works: admin_hash always holds the Admin's hash, and viewer_hash follows the user whose
// hash it holds.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/password"
)

// User roles.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// Names of the users the upgrade and the installer make.
const (
	DefaultAdminName = "Admin"
	DefaultUserName  = "User"
)

// Audit actions of the user changes.
const (
	ActionUserCreate   = "user.create"
	ActionUserPassword = "user.password"
	ActionUserRename   = "user.rename"
	ActionUserRemove   = "user.remove"
)

var (
	// ErrNameTaken means an active user already has the name.
	ErrNameTaken = errors.New("store: a user with this name exists")
	// ErrAdminExists means a second Admin was asked for.
	ErrAdminExists = errors.New("store: there is already an Admin")
	// ErrAdminProtected means the Admin was to be removed.
	ErrAdminProtected = errors.New("store: the Admin cannot be removed")
	// ErrBadUser means the role is unknown or the hash is empty.
	ErrBadUser = errors.New("store: user is not valid")
)

// User is one row of users. A removed user has RemovedAt set.
type User struct {
	ID                int64
	Name              string
	NameKey           string
	Role              string
	Hash              string `json:"-"` // never leaves the program
	Epoch             int    // raised by a new password and by removal; a session of an older epoch has ended
	MustChange        bool
	CreatedAt         time.Time
	CreatedBy         string
	PasswordChangedAt *time.Time
	LastLoginAt       *time.Time
	RemovedAt         *time.Time
	RemovedBy         string
	FromUpgrade       bool
}

// NewUser is the input of CreateUser. Hash is a password.Hash string.
type NewUser struct {
	Name       string
	Role       string
	Hash       string
	MustChange bool
}

const userColumns = `id, name, name_key, role, hash, epoch, must_change, created_at, created_by, password_changed_at,
	last_login_at, removed_at, removed_by, from_upgrade`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var created string
	var changed, login, removed, removedBy sql.NullString
	err := row.Scan(&u.ID, &u.Name, &u.NameKey, &u.Role, &u.Hash, &u.Epoch, &u.MustChange, &created, &u.CreatedBy,
		&changed, &login, &removed, &removedBy, &u.FromUpgrade)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.RemovedBy = removedBy.String
	if u.CreatedAt, err = parseDBTime("users.created_at", created); err != nil {
		return User{}, err
	}
	if u.PasswordChangedAt, err = parseOptDBTime("users.password_changed_at", changed); err != nil {
		return User{}, err
	}
	if u.LastLoginAt, err = parseOptDBTime("users.last_login_at", login); err != nil {
		return User{}, err
	}
	if u.RemovedAt, err = parseOptDBTime("users.removed_at", removed); err != nil {
		return User{}, err
	}
	return u, nil
}

func userByIDQ(ctx context.Context, q querier, id int64) (User, error) {
	return scanUser(q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
}

func userByNameKeyQ(ctx context.Context, q querier, key string) (User, error) {
	return scanUser(q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE name_key = ? AND removed_at IS NULL`,
		password.NameKey(key)))
}

func activeAdminQ(ctx context.Context, q querier) (User, error) {
	return scanUser(q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE role = ? AND removed_at IS NULL`, RoleAdmin))
}

// ListUsers returns the users, the Admin first, then by name. Removed users come last, only when asked for.
func (d *DB) ListUsers(ctx context.Context, includeRemoved bool) ([]User, error) {
	where := ` WHERE removed_at IS NULL`
	if includeRemoved {
		where = ""
	}
	rows, err := d.r.QueryContext(ctx, `SELECT `+userColumns+` FROM users`+where+
		` ORDER BY removed_at IS NOT NULL, role <> 'admin', name_key, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// UserByID returns the user, removed or not (check RemovedAt); ErrNotFound when there is none.
func (d *DB) UserByID(ctx context.Context, id int64) (User, error) { return userByIDQ(ctx, d.r, id) }

// UserByNameKey returns the active user of a name (any case, outer spaces ignored); ErrNotFound when none.
func (d *DB) UserByNameKey(ctx context.Context, key string) (User, error) {
	return userByNameKeyQ(ctx, d.r, key)
}

// UserByNameKey is DB.UserByNameKey inside the transaction.
func (tx *Tx) UserByNameKey(ctx context.Context, key string) (User, error) {
	return userByNameKeyQ(ctx, tx.tx, key)
}

// ActiveAdmin returns the Admin; ErrNotFound when none is set up.
func (d *DB) ActiveAdmin(ctx context.Context) (User, error) { return activeAdminQ(ctx, d.r) }

// ActiveAdmin is DB.ActiveAdmin inside the transaction.
func (tx *Tx) ActiveAdmin(ctx context.Context) (User, error) { return activeAdminQ(ctx, tx.tx) }

// uniqueError maps a unique-index violation to a named error.
func uniqueError(err error) error {
	m := err.Error()
	switch {
	case !strings.Contains(m, "UNIQUE constraint failed"):
		return err
	case strings.Contains(m, "users.name_key"):
		return ErrNameTaken
	case strings.Contains(m, "users.role"):
		return ErrAdminExists
	}
	return err
}

// CreateUser adds a user. The name is checked with password.CheckUserName and stored trimmed. A new Admin's
// hash also goes to settings admin_hash.
func (tx *Tx) CreateUser(ctx context.Context, n NewUser, by Actor) (User, error) {
	name, err := password.CheckUserName(n.Name)
	if err != nil {
		return User{}, err
	}
	if (n.Role != RoleAdmin && n.Role != RoleUser) || n.Hash == "" {
		return User{}, ErrBadUser
	}
	now := buildinfo.TS(tx.now())
	res, err := tx.tx.ExecContext(ctx, `
		INSERT INTO users(name, name_key, role, hash, must_change, created_at, created_by, password_changed_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		name, password.NameKey(name), n.Role, n.Hash, n.MustChange, now, by.Name, now)
	if err != nil {
		return User{}, uniqueError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, err
	}
	if n.Role == RoleAdmin {
		if err := tx.SetSetting(ctx, KeyAdminHash, n.Hash); err != nil {
			return User{}, err
		}
	}
	if err := tx.AppendAudit(ctx, by.Event(ActionUserCreate, name, map[string]any{"user_id": id, "role": n.Role})); err != nil {
		return User{}, err
	}
	return userByIDQ(ctx, tx.tx, id)
}

// CreateUser is Tx.CreateUser in its own transaction.
func (d *DB) CreateUser(ctx context.Context, n NewUser, by Actor) (User, error) {
	var u User
	err := d.Write(ctx, func(tx *Tx) error {
		var err error
		u, err = tx.CreateUser(ctx, n, by)
		return err
	})
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// activeUser returns the user of id when it is not removed.
func (tx *Tx) activeUser(ctx context.Context, id int64) (User, error) {
	u, err := userByIDQ(ctx, tx.tx, id)
	if err != nil {
		return User{}, err
	}
	if u.RemovedAt != nil {
		return User{}, ErrNotFound
	}
	return u, nil
}

// followViewerHash replaces settings viewer_hash with newHash when it holds oldHash.
func (tx *Tx) followViewerHash(ctx context.Context, oldHash, newHash string) error {
	v, ok, err := tx.GetSetting(ctx, KeyViewerHash)
	if err != nil || !ok || v != oldHash {
		return err
	}
	return tx.SetSetting(ctx, KeyViewerHash, newHash)
}

// SetUserPassword stores a new hash and raises the epoch, so the user's sessions end. mustChange makes the
// user choose another password at the next sign-in. ErrNotFound for a removed or unknown user.
func (tx *Tx) SetUserPassword(ctx context.Context, id int64, hash string, mustChange bool, by Actor) error {
	if hash == "" {
		return ErrBadUser
	}
	u, err := tx.activeUser(ctx, id)
	if err != nil {
		return err
	}
	if _, err := tx.tx.ExecContext(ctx,
		`UPDATE users SET hash = ?, epoch = epoch + 1, must_change = ?, password_changed_at = ? WHERE id = ?`,
		hash, mustChange, buildinfo.TS(tx.now()), id); err != nil {
		return err
	}
	if u.Role == RoleAdmin {
		err = tx.SetSetting(ctx, KeyAdminHash, hash)
	} else {
		err = tx.followViewerHash(ctx, u.Hash, hash)
	}
	if err != nil {
		return err
	}
	return tx.AppendAudit(ctx, by.Event(ActionUserPassword, u.Name, map[string]any{"user_id": id, "must_change": mustChange}))
}

// SetUserPassword is Tx.SetUserPassword in its own transaction.
func (d *DB) SetUserPassword(ctx context.Context, id int64, hash string, mustChange bool, by Actor) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.SetUserPassword(ctx, id, hash, mustChange, by) })
}

// RenameUser changes the name. It does not end sessions. The same name changes and records nothing.
func (tx *Tx) RenameUser(ctx context.Context, id int64, newName string, by Actor) error {
	name, err := password.CheckUserName(newName)
	if err != nil {
		return err
	}
	u, err := tx.activeUser(ctx, id)
	if err != nil {
		return err
	}
	if name == u.Name {
		return nil
	}
	if _, err := tx.tx.ExecContext(ctx, `UPDATE users SET name = ?, name_key = ? WHERE id = ?`,
		name, password.NameKey(name), id); err != nil {
		return uniqueError(err)
	}
	return tx.AppendAudit(ctx, by.Event(ActionUserRename, name, map[string]any{"user_id": id, "old_name": u.Name}))
}

// RenameUser is Tx.RenameUser in its own transaction.
func (d *DB) RenameUser(ctx context.Context, id int64, newName string, by Actor) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.RenameUser(ctx, id, newName, by) })
}

// RemoveUser marks a user removed and raises the epoch. The row stays for the audit log. The Admin cannot be
// removed. The old shared login ends too when it is this user's.
func (tx *Tx) RemoveUser(ctx context.Context, id int64, by Actor) error {
	u, err := tx.activeUser(ctx, id)
	if err != nil {
		return err
	}
	if u.Role == RoleAdmin {
		return ErrAdminProtected
	}
	if _, err := tx.tx.ExecContext(ctx, `UPDATE users SET removed_at = ?, removed_by = ?, epoch = epoch + 1 WHERE id = ?`,
		buildinfo.TS(tx.now()), by.Name, id); err != nil {
		return err
	}
	if err := tx.followViewerHash(ctx, u.Hash, ""); err != nil {
		return err
	}
	return tx.AppendAudit(ctx, by.Event(ActionUserRemove, u.Name, map[string]any{"user_id": id}))
}

// RemoveUser is Tx.RemoveUser in its own transaction.
func (d *DB) RemoveUser(ctx context.Context, id int64, by Actor) error {
	return d.Write(ctx, func(tx *Tx) error { return tx.RemoveUser(ctx, id, by) })
}

// TouchLastLogin records a successful sign-in. It writes no audit row: the caller records the sign-in itself.
func (d *DB) TouchLastLogin(ctx context.Context, id int64, at time.Time) error {
	return d.Write(ctx, func(tx *Tx) error {
		res, err := tx.tx.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ? AND removed_at IS NULL`,
			buildinfo.TS(at), id)
		if err != nil {
			return fmt.Errorf("store: last login: %w", err)
		}
		n, err := res.RowsAffected()
		if err == nil && n == 0 {
			return ErrNotFound
		}
		return err
	})
}

// SaveAdmin sets the Admin's password: it makes the Admin when there is none, else it stores the new hash and,
// when name is not empty, renames the Admin. An empty name for a new Admin is "Admin". It returns the Admin as
// stored. `aam set-password admin` and the installer use it.
func (tx *Tx) SaveAdmin(ctx context.Context, name, hash string, by Actor) (User, error) {
	admin, err := tx.ActiveAdmin(ctx)
	if errors.Is(err, ErrNotFound) {
		if name == "" {
			name = DefaultAdminName
		}
		return tx.CreateUser(ctx, NewUser{Name: name, Role: RoleAdmin, Hash: hash}, by)
	}
	if err != nil {
		return User{}, err
	}
	if name != "" {
		if err := tx.RenameUser(ctx, admin.ID, name, by); err != nil {
			return User{}, err
		}
	}
	if err := tx.SetUserPassword(ctx, admin.ID, hash, false, by); err != nil {
		return User{}, err
	}
	return userByIDQ(ctx, tx.tx, admin.ID)
}
