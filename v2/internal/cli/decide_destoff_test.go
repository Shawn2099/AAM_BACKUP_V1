package cli_test

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"aam/internal/cli"
	"aam/internal/config"
	"aam/internal/core/runner"
	"aam/internal/core/target"
	"aam/internal/notify"
	"aam/internal/store"
	"aam/internal/testsupport/diskfree"
	"aam/internal/testsupport/tempenv"
	"aam/internal/web"
)

// offDecideOps is the production DecisionOps wiring (liveDecisionOps) with the config passed, so the
// close_off_faults checks see the destination's mode.
type offDecideOps struct {
	env *tempenv.Env
	now time.Time
}

func (o offDecideOps) conf() *config.Config { return o.env.Config }

func (o offDecideOps) PrepareDecision(ctx context.Context, r cli.DecisionRequest) (cli.PreparedDecision, error) {
	return web.PrepareDecision(ctx, web.Deps{Store: o.env.DB, Now: func() time.Time { return o.now }, Config: o.conf}, r)
}

func (o offDecideOps) ApplyDecision(ctx context.Context, r cli.DecisionRequest) (cli.ApplyResult, error) {
	ntf := notify.New(notify.Deps{DB: o.env.DB, Config: o.conf, Paths: o.env.Paths, Now: func() time.Time { return o.now }})
	rn, err := runner.New(runner.Deps{
		DiskFree: diskfree.Fake, Store: o.env.DB, Targets: map[string]target.Target{"cloud": nil},
		Notify: ntf, Config: o.conf, Paths: o.env.Paths, Now: func() time.Time { return o.now },
	})
	if err != nil {
		return cli.ApplyResult{}, err
	}
	return rn.ApplyDecision(ctx, r)
}

// P183: `aam decide close_off_faults --target cloud` asks for CLOSE, then closes the open faults of the
// switched-off destination with the recorded reason and writes a USED decision row by the CLI user.
func TestCLIDecideCloseOffFaults(t *testing.T) {
	cfgText := strings.Replace(cfgForDecide(t), `schedule = "daily 22:00"`, `schedule = "off"`, 1)
	te := tempenv.New(t, tempenv.Options{ConfigTOML: cfgText})
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.FixedZone("IST", 5*3600+1800))
	ctx := context.Background()
	inc := store.Incident{
		Key: "run_failed|cloud|FY26-27|AAM-CLD-03|", Class: "run_failed", Kind: "ACTION", FaultCode: "AAM-CLD-03",
		Target: "cloud", FY: "FY26-27", Job: "backup", OpenedAt: now.Add(-48 * time.Hour), DetailJSON: "{}",
	}
	if err := te.DB.PutIncident(ctx, inc); err != nil {
		t.Fatal(err)
	}
	run := func(stdin string) (int, string) {
		out, errb := &bytes.Buffer{}, &bytes.Buffer{}
		code := runCLI(t, cli.Env{
			Stdin: strings.NewReader(stdin), Stdout: out, Stderr: errb, Paths: te.Paths,
			Win: fakeWin{elevated: true}, Decide: offDecideOps{env: te, now: now},
		}, "decide", "close_off_faults", "--target", "cloud")
		return code, out.String() + errb.String()
	}

	// The wrong word changes nothing.
	if code, out := run("ADOPT\n"); code != cli.ExitFail || !strings.Contains(out, "Type CLOSE to confirm:") {
		t.Fatalf("wrong word: exit %d, output %q", code, out)
	}
	if got, _ := te.DB.GetIncident(ctx, inc.Key); got == nil || got.ClosedAt != nil {
		t.Fatal("the fault closed without confirmation")
	}

	code, out := run("CLOSE\n")
	if code != cli.ExitOK || !strings.Contains(out, "AAM-CLD-03") {
		t.Fatalf("exit %d, output %q", code, out)
	}
	got, _ := te.DB.GetIncident(ctx, inc.Key)
	if got == nil || got.ClosedAt == nil || got.CloseNote == nil || *got.CloseNote != runner.CloseNoteDestOff {
		t.Fatalf("incident after approval = %+v", got)
	}
	m := savedDecisionRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("output lacks the decision id: %q", out)
	}
	id, _ := strconv.ParseInt(m[1], 10, 64)
	d, err := te.DB.GetDecision(ctx, id)
	if err != nil || d.Kind != "close_off_faults" || d.State != "USED" || d.CreatedBy != decideActor {
		t.Fatalf("decision = %+v %v", d, err)
	}
}
