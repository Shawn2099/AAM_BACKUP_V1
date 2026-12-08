package cli

// `aam users` (P281): the list of the Admin and the Users with role and last sign-in. It changes nothing and
// shows no hash.

import (
	"context"
	"fmt"
	"text/tabwriter"

	"aam/internal/buildinfo"
	"aam/internal/store"
)

const usersUsage = "Usage: aam users\n" +
	"  Shows each user: name, role and last login. It changes nothing."

// roleLabel is the role as it is shown to people.
func roleLabel(role string) string {
	if role == store.RoleAdmin {
		return "Admin"
	}
	return "User"
}

func cmdUsers(env Env, args []string) int {
	if len(args) > 0 {
		fmt.Fprintln(env.Stderr, usersUsage)
		return ExitUsage
	}
	ctx := context.Background()
	db, code := openUsersDB(ctx, env)
	if db == nil {
		return code
	}
	defer func() { _ = db.Close() }()

	users, err := db.ListUsers(ctx, false)
	if err != nil {
		fmt.Fprintf(env.Stderr, "AAM Backup cannot read the users: %v\n", err)
		return ExitFail
	}
	if len(users) == 0 {
		fmt.Fprintln(env.Stdout, "There are no users. To make the Admin, run: aam set-password admin")
		return ExitOK
	}
	w := tabwriter.NewWriter(env.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Name\tRole\tLast Login")
	for _, u := range users {
		last := "Never"
		if u.LastLoginAt != nil {
			last = u.LastLoginAt.In(buildinfo.IST()).Format("2 Jan 2006 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", u.Name, roleLabel(u.Role), last)
	}
	if err := w.Flush(); err != nil {
		return ExitFail
	}
	return ExitOK
}
