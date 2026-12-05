package setup_test

import (
	"context"
	"strings"
	"testing"

	"aam/internal/password"
	"aam/internal/setup"
	"aam/internal/store"
)

func usersByName(t *testing.T, db *store.DB) map[string]store.User {
	t.Helper()
	users, err := db.ListUsers(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.User{}
	for _, u := range users {
		out[u.Name] = u
	}
	return out
}

// P281: admin_password makes the Admin (named by admin_name), viewer_password (deprecated) the user "User"; a
// re-run resets them; the old sign-in settings follow; the audit log says setup did it.
func TestInstallAnswersMakeUsers(t *testing.T) {
	f := newInstallFixture(t)
	a := f.minimalAnswers()
	a.AdminName, a.AdminPassword, a.ViewerPassword = "Anil Kumar", testAdminPW, testViewerPW
	res := f.install(t, a, okProbes)
	if res.Exit != 0 {
		t.Fatalf("install: %+v", res)
	}
	for _, want := range []string{"dashboard_password: done (admin, viewer set)", "viewer_password is deprecated", "Anil Kumar"} {
		if !strings.Contains(res.Report, want) {
			t.Errorf("report lacks %q:\n%s", want, res.Report)
		}
	}
	db := openTool(t, f.p)
	ctx := context.Background()
	check := func(name, role, key, pw string, epoch int) {
		t.Helper()
		u := usersByName(t, db)[name]
		h, _, _ := db.GetSetting(ctx, key)
		if u.Role != role || u.Epoch != epoch || u.Hash != h {
			t.Fatalf("%s: %+v (setting equal: %v)", name, u, u.Hash == h)
		}
		if ok, err := password.Verify(u.Hash, pw); err != nil || !ok {
			t.Errorf("%s: the hash does not verify: %v", name, err)
		}
	}
	check("Anil Kumar", store.RoleAdmin, store.KeyAdminHash, testAdminPW, 1)
	check("User", store.RoleUser, store.KeyViewerHash, testViewerPW, 1)

	b := f.minimalAnswers()
	b.AdminPassword, b.ViewerPassword = "other-admin-9876", "other-user-5432"
	res = f.install(t, b, okProbes)
	if res.Exit != 0 {
		t.Fatalf("re-run: %+v", res)
	}
	check("Anil Kumar", store.RoleAdmin, store.KeyAdminHash, "other-admin-9876", 2)
	check("User", store.RoleUser, store.KeyViewerHash, "other-user-5432", 2)
	if n := len(usersByName(t, db)); n != 2 {
		t.Errorf("users = %d, want 2", n)
	}
	if res := f.installRaw(t, nil, `{"admin_name":"Meera"}`); res.Exit != 0 {
		t.Fatalf("rename re-run: %+v", res)
	}
	check("Meera", store.RoleAdmin, store.KeyAdminHash, "other-admin-9876", 2)

	events, err := db.ListAudit(ctx, store.AuditFilter{})
	if err != nil || len(events) == 0 {
		t.Fatalf("audit: %d %v", len(events), err)
	}
	for _, e := range events {
		if e.ActorKind != store.ActorSetup || e.ActorName == "" {
			t.Errorf("event %+v", e)
		}
	}
}

// The name rules reach the answers file, and the password must not be the Admin's name.
func TestInstallAdminNameRules(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*setup.Answers)
		want string
	}{
		{"bad character", func(a *setup.Answers) { a.AdminName = "a@b" }, "does not accept admin_name"},
		{"User with a viewer password", func(a *setup.Answers) { a.AdminName, a.ViewerPassword = "user", testViewerPW }, `must not be "User"`},
		{"password is the name", func(a *setup.Answers) { a.AdminName, a.AdminPassword = "Anil Kumar Nair", "ANIL kumar nair" }, "must not be the same as the name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInstallFixture(t)
			a := f.minimalAnswers()
			tc.set(&a)
			res := f.install(t, a, okProbes)
			if res.Exit != 1 || !strings.Contains(res.Report, tc.want) || strings.Contains(res.Report, a.AdminPassword) {
				t.Fatalf("exit %d, want 1 with %q:\n%s", res.Exit, tc.want, res.Report)
			}
		})
	}
}
