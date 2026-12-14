package web

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"aam/internal/store"
)

// W10: the actions that write no log line of their own get one from audit(), so the app log and the Audit Trail agree.
func TestAuditWritesAppLogLine(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	by := store.Actor{Kind: store.ActorWeb, ID: 1, Name: "Admin", Role: store.RoleAdmin}
	audit(context.Background(), nil, log, by, auditClose, "nas", nil) // no store: nothing is written
	if buf.Len() != 0 {
		t.Fatalf("a missing store must write nothing, got %q", buf.String())
	}
	e := newSrvEnv(t, nil)
	for _, a := range []string{auditClose, auditLogout, auditReportDl} {
		buf.Reset()
		audit(context.Background(), e.env.DB, log, by, a, "nas", nil)
		if !strings.Contains(buf.String(), "actor=web:Admin") || !strings.Contains(buf.String(), "target=nas") {
			t.Errorf("%s: no log line with the actor, got %q", a, buf.String())
		}
	}
}
