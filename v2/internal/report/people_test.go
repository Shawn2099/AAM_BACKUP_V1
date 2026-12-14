package report

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"aam/internal/store"
)

// P281: "Who Did What" lists people's actions of the period without logins, at most 10 rows and then the number
// of the others. A report with no such action has no section.
func TestP281_WhoDidWhat(t *testing.T) {
	p := Weekly(time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC))
	by := store.Actor{Kind: store.ActorWeb, ID: 2, Name: "Priya", Role: store.RoleUser}
	event := func(a store.Actor, action, target string, at time.Time) store.AuditEvent {
		e := a.Event(action, target, nil)
		e.At = at
		return e
	}
	in := p.Start.Add(time.Hour)
	skipped := []store.AuditEvent{
		event(by, "login", "", in), event(by, "login.fail", "", in), event(by, "logout", "", in),
		event(store.Actor{Kind: store.ActorSystem}, store.ActionUserCreate, "X", in),
		event(by, "run.backup", "nas", p.Start.Add(-time.Second)), event(by, "run.backup", "nas", p.End),
	}
	input := Input{Kind: KindWeekly, Period: p, GeneratedAt: p.End, Audit: skipped}
	m := Build(input)
	html, err := RenderHTML(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.People) != 0 || strings.Contains(html, "Who Did What") {
		t.Errorf("section with no action of a person: %+v", m.People)
	}

	for i := range 12 {
		input.Audit = append(input.Audit, event(by, "run.verify", "cloud", in.Add(time.Duration(i)*time.Minute)))
	}
	m = Build(input)
	if len(m.People) != peopleShown || m.PeopleMore != 2 {
		t.Fatalf("rows = %d, more = %d, want 10 and 2", len(m.People), m.PeopleMore)
	}
	html, err = RenderHTML(m)
	if err != nil {
		t.Fatal(err)
	}
	// P289: the email body has one short line, not the list; the list is in the PDF.
	if !strings.Contains(html, whoDidWhatLine) {
		t.Errorf("HTML lacks %q", whoDidWhatLine)
	}
	for _, not := range []string{"Who Did What", "Priya", "Pressed Verify Now for the cloud", fmt.Sprintf("and %d more", 2)} {
		if strings.Contains(html, not) {
			t.Errorf("HTML still has %q", not)
		}
	}
	if body, err := RenderPDF(m); err != nil || len(body) == 0 {
		t.Errorf("PDF: %d bytes, %v", len(body), err)
	}
}

// W10: a closed item whose title names the destination does not say it twice.
func TestDescribeActionCloseNoRepeat(t *testing.T) {
	by := store.Actor{Kind: store.ActorWeb, ID: 1, Name: "Admin", Role: store.RoleAdmin}
	got := DescribeAction(by.Event("notice.close", "nas", map[string]any{"title": "The NAS did not start"}))
	if got != "Closed the item: The NAS did not start" {
		t.Errorf("got %q", got)
	}
	got = DescribeAction(by.Event("notice.close", "nas", map[string]any{"title": "Some files were skipped"}))
	if got != "Closed the item: Some files were skipped on the NAS" {
		t.Errorf("got %q", got)
	}
}
