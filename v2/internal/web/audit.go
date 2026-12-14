package web

// The audit rows the dashboard writes (P281): who did what, and when. No detail ever holds a password, a hash,
// a secret value or a name that is not a user.

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"aam/internal/store"
)

// Audit actions of the dashboard.
const (
	auditLogin     = "login"
	auditLoginFail = "login.fail"
	auditLogout    = "logout"
	auditRunBackup = "run.backup"
	auditRunVerify = "run.verify"
	auditDecision  = "decision"
	auditClose     = "notice.close"
	auditReportEm  = "report.email"
	auditReportDl  = "report.download"
	auditSettings  = "settings.save"
	auditSecret    = "secret.set"
	auditCheckNow  = "check.now"
	auditTestMail  = "test.mail"
	auditRestart   = "restart"
)

// audit adds one row. A failed write is logged; the action it records is already done.
func audit(ctx context.Context, db *store.DB, log *slog.Logger, by store.Actor, action, target string, detail map[string]any) {
	if db == nil {
		return
	}
	if err := db.AppendAudit(context.WithoutCancel(ctx), by.Event(action, target, detail)); err != nil {
		log.Error("audit", "action", action, "err", err.Error())
	}
	// The actions that write no log line of their own get one here, so that the app log and the Audit Trail agree.
	switch action {
	case auditClose, auditLogout, auditReportDl:
		log.Info(strings.ReplaceAll(action, ".", "_"), "target", target, "actor", webActorPrefix+by.Name)
	}
}

// failedLoginWindow joins the failed logins of one user from one address into one row.
const failedLoginWindow = 10 * time.Minute

type failKey struct {
	user   int64 // 0 for a name that is not a user
	remote string
}

type failState struct {
	since time.Time
	more  int // failures after the row that opened the window
}

// failedLogins coalesces the audit rows of failed logins: the first failure of (user, address) in a window is
// written, the others are counted and the count goes into the next row.
type failedLogins struct {
	mu sync.Mutex
	m  map[failKey]*failState
}

func (f *failedLogins) record(ctx context.Context, db *store.DB, user *store.User, remote string, now time.Time, log *slog.Logger) {
	k := failKey{remote: remote}
	by := store.Actor{Kind: store.ActorWeb, Remote: remote}
	if user != nil {
		k.user = user.ID
		by.ID, by.Name, by.Role = user.ID, user.Name, user.Role
	}
	f.mu.Lock()
	if f.m == nil {
		f.m = map[failKey]*failState{}
	}
	s := f.m[k]
	if s != nil && now.Sub(s.since) < failedLoginWindow {
		s.more++
		f.mu.Unlock()
		return
	}
	var detail map[string]any
	if s != nil && s.more > 0 {
		detail = map[string]any{"earlier_failures": s.more}
	}
	if len(f.m) >= loginIPMax {
		clear(f.m)
	}
	f.m[k] = &failState{since: now}
	f.mu.Unlock()
	audit(ctx, db, log, by, auditLoginFail, "", detail)
}
