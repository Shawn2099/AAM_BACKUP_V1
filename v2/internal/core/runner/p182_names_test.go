package runner_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/buildinfo"
	"aam/internal/core/faults"
	"aam/internal/core/guard"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/store"
)

// Year folder resolution through the real runner, store and (where it matters) notify: fy.PlanPass decides,
// planYearFolder gathers the listing of the root the pass reads and the remembered destination name (P17, P78,
// P115, P116, P117, P178, P182, P191, P192, FY-3).

// p182Dirs lists the direct subfolders of dir, sorted.
func p182Dirs(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// yfJan2 is 2 January 2027, 23:00 IST: the current year FY26-27 and the next year FY27-28 are both open (P181).
var yfJan2 = time.Date(2027, time.January, 2, 23, 0, 0, 0, buildinfo.IST())

const (
	yfCur  = "FY26-27"
	yfNext = "FY27-28"
)

// yfRig is a pipe rig with both destinations whose source root holds the given folders (each with doc.txt). The
// passes read the drive (no snapshot): the rig's fake snapshot path does not exist on disk, so the walk of a
// missing folder inside it would report the whole source root missing (measureWalk). The client-layout test runs
// with the snapshot, so the listing of the snapshot root is covered too.
func yfRig(t *testing.T, realNotify bool, folders ...string) *pipeRig {
	return yfRigSnap(t, realNotify, false, folders...)
}

func yfRigSnap(t *testing.T, realNotify, withSnap bool, folders ...string) *pipeRig {
	t.Helper()
	g := newPipeRig(t, pipeOpts{years: folders, realNotify: realNotify, noSnap: !withSnap,
		targets: []target.Target{&pipeTarget{name: "cloud", kind: "cloud", root: "aam_gcs:bucket"}, nasTarget()}})
	g.env.Clock.Set(yfJan2)
	return g
}

// yfNight writes and runs the night occurrence of targetName at at with the current and next year, and returns
// its rows by year.
func (g *pipeRig) yfNight(targetName string, at time.Time) map[string]store.Run {
	g.t.Helper()
	ctx := context.Background()
	var res runner.OccurrenceResult
	if err := g.env.DB.Write(ctx, func(tx *store.Tx) error {
		var err error
		res, err = g.r.WriteOccurrence(ctx, tx, runner.OccurrenceSpec{Job: "backup", Target: targetName, ScheduledFor: at, Trigger: "scheduled",
			Passes: []runner.PassSpec{{FY: yfCur, Order: 0}, {FY: yfNext, Order: 2}}, EnqueuedAt: at})
		return err
	}); err != nil {
		g.t.Fatal(err)
	}
	g.run(ctx, g.row(res.RowIDs[0]))
	out := map[string]store.Run{}
	for _, id := range res.RowIDs {
		r := g.row(id)
		out[r.FY] = r
	}
	return out
}

// yfFrom returns the transfer whose source folder is folder.
func yfFrom(got [][2]string, folder string) ([2]string, bool) {
	for _, g := range got {
		if strings.HasSuffix(g[0], `\`+folder) {
			return g, true
		}
	}
	return [2]string{}, false
}

// yfTransfers returns the source and destination of every sync since the call count from.
func (g *pipeRig) yfTransfers(from int) [][2]string {
	var out [][2]string
	for _, req := range g.tool.steps("transfer")[from:] {
		out = append(out, [2]string{req.Args[1], req.Args[2]})
	}
	return out
}

func yfRemote(targetName, folder string) string {
	if targetName == "cloud" {
		return "aam_gcs:bucket/" + folder
	}
	return `\\nas.invalid\aam\` + folder
}

func (g *pipeRig) yfRemembered(targetName, fyName string) string {
	g.t.Helper()
	v, _, err := g.env.DB.GetSetting(context.Background(), store.KeyFYDestName(targetName, fyName))
	if err != nil {
		g.t.Fatal(err)
	}
	return v
}

// yfOpenIncidents returns the open year-folder incidents (AAM-FY-05, AAM-FY-06). The rig reads without a
// snapshot, so the without-snapshot notice (AAM-SNP-01) also opens after 3 nights; it is not under test here.
func (g *pipeRig) yfOpenIncidents() []store.Incident {
	g.t.Helper()
	all, err := g.env.DB.OpenIncidents(context.Background(), nil)
	if err != nil {
		g.t.Fatal(err)
	}
	var inc []store.Incident
	for _, i := range all {
		if i.Class == "yearfolder" {
			inc = append(inc, i)
		}
	}
	return inc
}

func yfRename(t *testing.T, src, from, to string) {
	t.Helper()
	if err := os.Rename(filepath.Join(src, from), filepath.Join(src, to)); err != nil {
		t.Fatal(err)
	}
}

// The guard code constants equal the catalog's.
func TestYearFolderCodes(t *testing.T) {
	if guard.CodeYearFolderGone != faults.CodeFY05 || guard.CodeYearFolderSeveral != faults.CodeFY06 {
		t.Fatalf("guard codes %s %s != faults %s %s", guard.CodeYearFolderGone, guard.CodeYearFolderSeveral, faults.CodeFY05, faults.CodeFY06)
	}
}

// The client's layout on 2 January (P178, P181): `Archive`, `FY 26-27`, `FY 27-28`. Both years are backed up on
// both destinations from the folders as named, each to a destination folder of the same name (FY-3); the names
// are remembered (P117); nothing is created or touched at the source, and `Archive` is never read. Before this
// change the pass read only `FY26-27` and failed AAM-SRC-01.
func TestYearFolder_ClientLayoutBothDestinations(t *testing.T) {
	g := yfRigSnap(t, false, true, "Archive", "FY 26-27", "FY 27-28")
	before := p182Dirs(t, g.src)
	for _, tn := range []string{"nas", "cloud"} {
		n := len(g.tool.steps("transfer"))
		rows := g.yfNight(tn, yfJan2)
		for _, f := range []string{yfCur, yfNext} {
			g.wantStatus(rows[f].ID, "SUCCESS", "", "")
		}
		got := g.yfTransfers(n)
		if len(got) != 2 {
			t.Fatalf("%s: transfers %v, want 2", tn, got)
		}
		for _, folder := range []string{"FY 26-27", "FY 27-28"} {
			if tr, ok := yfFrom(got, folder); !ok || tr[1] != yfRemote(tn, folder) {
				t.Errorf("%s transfers %q: want ...\\%s -> %s", tn, got, folder, yfRemote(tn, folder))
			}
		}
		for _, tr := range got {
			if strings.Contains(tr[0], "Archive") {
				t.Errorf("%s read Archive: %q", tn, tr[0])
			}
		}
		if g.yfRemembered(tn, yfCur) != "FY 26-27" || g.yfRemembered(tn, yfNext) != "FY 27-28" {
			t.Errorf("%s remembered %q %q", tn, g.yfRemembered(tn, yfCur), g.yfRemembered(tn, yfNext))
		}
	}
	if got := p182Dirs(t, g.src); !reflect.DeepEqual(got, before) {
		t.Errorf("source folders %v -> %v: nothing may be created", before, got)
	}
}

// P117: after the first backup, a change of capitals or spacing at the source still writes to the same
// destination folder; the remembered name does not change.
func TestYearFolder_RenamedSlightlySameDestination(t *testing.T) {
	g := yfRig(t, false, "Archive", "FY 26-27", "FY 27-28")
	g.yfNight("nas", yfJan2)
	yfRename(t, g.src, "FY 26-27", "fy26-27")
	g.env.Clock.Advance(24 * time.Hour)
	n := len(g.tool.steps("transfer"))
	rows := g.yfNight("nas", yfJan2.Add(24*time.Hour))
	g.wantStatus(rows[yfCur].ID, "SUCCESS", "", "")
	got := g.yfTransfers(n)
	if tr, ok := yfFrom(got, "fy26-27"); !ok || tr[1] != yfRemote("nas", "FY 26-27") {
		t.Fatalf("transfers %q, want ...\\fy26-27 -> %s", got, yfRemote("nas", "FY 26-27"))
	}
	if g.yfRemembered("nas", yfCur) != "FY 26-27" {
		t.Fatalf("remembered %q", g.yfRemembered("nas", yfCur))
	}
}

// P78, P115, P191: a backed-up year folder renamed to something that no longer matches stops that year on both
// destinations with one critical mail (one incident without a target); the folder is not created again; the
// other year runs. Once the name is back, the next run resumes by itself and the incident closes.
func TestYearFolder_BackedUpFolderGoneStopsWithOneMail(t *testing.T) {
	g := yfRig(t, true, "Archive", "FY 26-27", "FY 27-28")
	for _, tn := range []string{"nas", "cloud"} {
		g.yfNight(tn, yfJan2)
	}
	yfRename(t, g.src, "FY 26-27", "FY 26-27 old")
	before := p182Dirs(t, g.src)
	g.env.Clock.Advance(24 * time.Hour)
	sends := *g.sends
	for _, tn := range []string{"nas", "cloud"} {
		n := len(g.tool.steps("transfer"))
		rows := g.yfNight(tn, yfJan2.Add(24*time.Hour))
		g.wantStatus(rows[yfCur].ID, "FAILED", "fault", faults.CodeFY05)
		g.wantStatus(rows[yfNext].ID, "SUCCESS", "", "")
		if got := g.yfTransfers(n); len(got) != 1 || !strings.HasSuffix(got[0][0], `\FY 27-28`) {
			t.Fatalf("%s transfers %v, want the next year only", tn, got)
		}
	}
	if got := p182Dirs(t, g.src); !reflect.DeepEqual(got, before) {
		t.Fatalf("source folders %v -> %v: a backed-up year folder is never created again (P78)", before, got)
	}
	inc := g.yfOpenIncidents()
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeFY05 || inc[0].Target != "" || inc[0].FY != yfCur || inc[0].Sends != 1 || !inc[0].Critical {
		t.Fatalf("incidents = %+v, want one critical %s for %s without a target, mailed once", inc, faults.CodeFY05, yfCur)
	}
	if *g.sends-sends != 1 {
		t.Fatalf("mails = %d, want 1", *g.sends-sends)
	}

	// A second night still missing: no new mail.
	g.env.Clock.Advance(24 * time.Hour)
	rows := g.yfNight("nas", yfJan2.Add(48*time.Hour))
	g.wantStatus(rows[yfCur].ID, "FAILED", "fault", faults.CodeFY05)
	if inc := g.yfOpenIncidents(); len(inc) != 1 || inc[0].Sends != 1 {
		t.Fatalf("a second night mailed again: %+v", inc)
	}

	// Staff restore the name (a small variation is fine): the next run resumes and the incident closes.
	yfRename(t, g.src, "FY 26-27 old", "FY26-27")
	g.env.Clock.Advance(24 * time.Hour)
	n := len(g.tool.steps("transfer"))
	rows = g.yfNight("nas", yfJan2.Add(72*time.Hour))
	g.wantStatus(rows[yfCur].ID, "SUCCESS", "", "")
	got := g.yfTransfers(n)
	if tr, ok := yfFrom(got, "FY26-27"); !ok || tr[1] != yfRemote("nas", "FY 26-27") {
		t.Fatalf("resumed: transfers %q, want FY26-27 into the remembered folder", got)
	}
	if inc := g.yfOpenIncidents(); len(inc) != 0 {
		t.Fatalf("incidents after the folder is back = %+v", inc)
	}
}

// P116: the empty next-year folder the program made, never backed up, deleted by staff: created again in the
// current year's style, with no mail. It is never remembered while it holds only the README (nothing to do).
func TestYearFolder_EmptyNextYearDeletedIsCreatedAgain(t *testing.T) {
	g := yfRig(t, true, "Archive", "FY 26-27")
	g.tool.guard.sizeStdout = `{"count":0,"bytes":0}`
	for night := 0; night < 2; night++ {
		at := yfJan2.Add(time.Duration(night) * 24 * time.Hour)
		g.env.Clock.Set(at)
		rows := g.yfNight("nas", at)
		g.wantStatus(rows[yfNext].ID, "SUCCESS", "nothing_to_do", "")
		if got := p182Dirs(t, g.src); !reflect.DeepEqual(got, []string{"Archive", "FY 26-27", "FY 27-28"}) {
			t.Fatalf("night %d: source folders %v", night, got)
		}
		if v := g.yfRemembered("nas", yfNext); v != "" {
			t.Fatalf("night %d: next year remembered %q with nothing copied", night, v)
		}
		if err := os.RemoveAll(filepath.Join(g.src, "FY 27-28")); err != nil {
			t.Fatal(err)
		}
	}
	for _, inc := range g.yfOpenIncidents() {
		if inc.FY == yfNext {
			t.Fatalf("incident for the deleted empty folder: %+v", inc)
		}
	}
}

// P192 (replaces "back up both" of FY-4): two folders for one year stop that year on both destinations with one
// mail naming the folders; the other year runs; once only one folder is left the year resumes and the incident
// closes.
func TestYearFolder_TwoFoldersOneYearStops(t *testing.T) {
	g := yfRig(t, true, "Archive", "FY 26-27", "FY26-27", "FY 27-28")
	before := p182Dirs(t, g.src)
	for _, tn := range []string{"nas", "cloud"} {
		n := len(g.tool.steps("transfer"))
		rows := g.yfNight(tn, yfJan2)
		g.wantStatus(rows[yfCur].ID, "FAILED", "fault", faults.CodeFY06)
		g.wantStatus(rows[yfNext].ID, "SUCCESS", "", "")
		if got := g.yfTransfers(n); len(got) != 1 || !strings.HasSuffix(got[0][0], `\FY 27-28`) {
			t.Fatalf("%s transfers %v, want the next year only", tn, got)
		}
		if v := g.yfRemembered(tn, yfCur); v != "" {
			t.Fatalf("%s remembered %q for a stopped year", tn, v)
		}
	}
	if got := p182Dirs(t, g.src); !reflect.DeepEqual(got, before) {
		t.Fatalf("source folders %v -> %v", before, got)
	}
	inc := g.yfOpenIncidents()
	if len(inc) != 1 || inc[0].FaultCode != faults.CodeFY06 || inc[0].Target != "" || inc[0].Sends != 1 {
		t.Fatalf("incidents = %+v, want one %s without a target, mailed once", inc, faults.CodeFY06)
	}
	if !strings.Contains(inc[0].DetailJSON, "FY 26-27; FY26-27") {
		t.Fatalf("mail variables %s do not name the folders", inc[0].DetailJSON)
	}

	if err := os.RemoveAll(filepath.Join(g.src, "FY26-27")); err != nil {
		t.Fatal(err)
	}
	g.env.Clock.Advance(24 * time.Hour)
	rows := g.yfNight("cloud", yfJan2.Add(24*time.Hour))
	g.wantStatus(rows[yfCur].ID, "SUCCESS", "", "")
	if inc := g.yfOpenIncidents(); len(inc) != 0 {
		t.Fatalf("incidents after one folder is left = %+v", inc)
	}
}

// A year copied by a build before P117 (copy started, no remembered name) keeps writing to the canonical
// destination folder the old build used, though the source folder is now written `FY 26-27`.
func TestYearFolder_LegacyCopyKeepsCanonicalDestination(t *testing.T) {
	g := yfRig(t, false, "FY26-27", "FY27-28")
	g.yfNight("cloud", yfJan2)
	for _, f := range []string{yfCur, yfNext} {
		if err := g.env.DB.Write(context.Background(), func(tx *store.Tx) error {
			return tx.DeleteSetting(context.Background(), store.KeyFYDestName("cloud", f))
		}); err != nil {
			t.Fatal(err)
		}
	}
	yfRename(t, g.src, "FY26-27", "FY 26-27")
	g.env.Clock.Advance(24 * time.Hour)
	n := len(g.tool.steps("transfer"))
	rows := g.yfNight("cloud", yfJan2.Add(24*time.Hour))
	g.wantStatus(rows[yfCur].ID, "SUCCESS", "", "")
	got := g.yfTransfers(n)
	if tr, ok := yfFrom(got, "FY 26-27"); !ok || tr[1] != yfRemote("cloud", "FY26-27") {
		t.Fatalf("legacy transfers %q, want FY 26-27 into %s", got, yfRemote("cloud", "FY26-27"))
	}
	if v := g.yfRemembered("cloud", yfCur); v != "FY26-27" {
		t.Fatalf("legacy name not stored: %q", v)
	}
}

// P78 across destinations: a year copied to the NAS only (the cloud did not run that night) whose folder then goes
// missing stops on the cloud too. The cloud's pass must not create the folder again: an empty new folder would end
// the cloud's pass good, close the mail, and leave the NAS blocked on an empty source.
func TestYearFolder_BackedUpOnOneDestinationOnlyNotRecreatedByTheOther(t *testing.T) {
	g := yfRig(t, true, "Archive", "FY 26-27", "FY 27-28")
	g.yfNight("nas", yfJan2)
	if err := os.RemoveAll(filepath.Join(g.src, "FY 27-28")); err != nil {
		t.Fatal(err)
	}
	before := p182Dirs(t, g.src)
	g.env.Clock.Advance(24 * time.Hour)
	for _, tn := range []string{"cloud", "nas"} {
		rows := g.yfNight(tn, yfJan2.Add(24*time.Hour))
		g.wantStatus(rows[yfNext].ID, "FAILED", "fault", faults.CodeFY05)
	}
	if got := p182Dirs(t, g.src); !reflect.DeepEqual(got, before) {
		t.Fatalf("source folders %v -> %v: the folder backed up to the NAS was made again by the cloud's pass", before, got)
	}
	if inc := g.yfOpenIncidents(); len(inc) != 1 || inc[0].FY != yfNext || inc[0].Sends != 1 {
		t.Fatalf("incidents = %+v, want one for %s mailed once", inc, yfNext)
	}
}
