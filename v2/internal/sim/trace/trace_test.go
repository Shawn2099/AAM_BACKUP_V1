//go:build sim

package trace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A good night: tick, one NAS occurrence with two year passes, one rerun in the second pass.
const goodNight = `{"ts":"2026-12-22T21:30:00.000+05:30","seq":1,"boot":"b1","step":"S0","edge":"start"}
{"ts":"2026-12-22T21:30:00.010+05:30","seq":2,"boot":"b1","step":"S0","edge":"end","outcome":"ok","data":{"queued":["nas"]}}
{"ts":"2026-12-22T21:30:01.000+05:30","seq":3,"boot":"b1","step":"S1","edge":"start","occ":"nas@2026-12-22T21:30","target":"nas"}
{"ts":"2026-12-22T21:30:01.100+05:30","seq":4,"boot":"b1","step":"S1","edge":"end","occ":"nas@2026-12-22T21:30","target":"nas","outcome":"ok"}
{"ts":"2026-12-22T21:30:01.200+05:30","seq":5,"boot":"b1","step":"S2","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:30:01.300+05:30","seq":6,"boot":"b1","step":"S2","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"ok"}
{"ts":"2026-12-22T21:30:01.400+05:30","seq":7,"boot":"b1","step":"S3","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:30:01.500+05:30","seq":8,"boot":"b1","step":"S3","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"ok"}
{"ts":"2026-12-22T21:30:02.000+05:30","seq":9,"boot":"b1","step":"S4","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:30:04.000+05:30","seq":10,"boot":"b1","step":"S4","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"ok"}
{"ts":"2026-12-22T21:30:05.000+05:30","seq":11,"boot":"b1","step":"S5","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:31:05.000+05:30","seq":12,"boot":"b1","step":"S5","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"ok"}
{"ts":"2026-12-22T21:31:06.000+05:30","seq":13,"boot":"b1","step":"S6","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:31:07.000+05:30","seq":14,"boot":"b1","step":"S6","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"ok"}
{"ts":"2026-12-22T21:31:08.000+05:30","seq":15,"boot":"b1","step":"S7","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY25-26"}
{"ts":"2026-12-22T21:31:09.000+05:30","seq":16,"boot":"b1","step":"S7a","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY25-26"}
{"ts":"2026-12-22T21:32:09.000+05:30","seq":17,"boot":"b1","step":"S7a","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY25-26","outcome":"ok"}
{"ts":"2026-12-22T21:32:10.000+05:30","seq":18,"boot":"b1","step":"S7f","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY25-26"}
{"ts":"2026-12-22T21:32:10.000+05:30","seq":19,"boot":"b1","step":"S7f","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY25-26","outcome":"ok"}
{"ts":"2026-12-22T21:32:11.000+05:30","seq":20,"boot":"b1","step":"S7","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY26-27"}
{"ts":"2026-12-22T21:32:12.000+05:30","seq":21,"boot":"b1","step":"S7a","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY26-27"}
{"ts":"2026-12-22T21:33:12.000+05:30","seq":22,"boot":"b1","step":"S7a","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY26-27","outcome":"ok"}
{"ts":"2026-12-22T21:33:13.000+05:30","seq":23,"boot":"b1","step":"S7b","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY26-27"}
{"ts":"2026-12-22T21:33:13.000+05:30","seq":24,"boot":"b1","step":"S7b","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY26-27","outcome":"ok"}
{"ts":"2026-12-22T21:33:14.000+05:30","seq":25,"boot":"b1","step":"S7c","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY26-27"}
{"ts":"2026-12-22T21:33:20.000+05:30","seq":26,"boot":"b1","step":"S7c","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY26-27","outcome":"ok"}
{"ts":"2026-12-22T21:33:21.000+05:30","seq":27,"boot":"b1","step":"S7f","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY26-27"}
{"ts":"2026-12-22T21:33:21.000+05:30","seq":28,"boot":"b1","step":"S7f","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY26-27","outcome":"ok"}
{"ts":"2026-12-22T21:33:22.000+05:30","seq":29,"boot":"b1","step":"S8","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:33:22.000+05:30","seq":30,"boot":"b1","step":"S8","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"skip","reason":"no_year_step"}
{"ts":"2026-12-22T21:33:23.000+05:30","seq":31,"boot":"b1","step":"S9","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:33:30.000+05:30","seq":32,"boot":"b1","step":"S9","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"ok"}
{"ts":"2026-12-22T21:33:31.000+05:30","seq":33,"boot":"b1","step":"S10","edge":"start","occ":"nas@2026-12-22T21:30"}
{"ts":"2026-12-22T21:33:31.000+05:30","seq":34,"boot":"b1","step":"S10","edge":"end","occ":"nas@2026-12-22T21:30","outcome":"ok"}
`

func mustParse(t *testing.T, s string) []Rec {
	t.Helper()
	recs, probs := Parse([]byte(s), "2026-12-22.jsonl")
	for _, p := range probs {
		if !p.Torn {
			t.Fatalf("problem: %v", p)
		}
	}
	return recs
}

func TestGoodNightIsClean(t *testing.T) {
	recs := mustParse(t, goodNight)
	if len(recs) != 34 {
		t.Fatalf("%d records", len(recs))
	}
	if f := Check(recs); len(f) != 0 {
		t.Fatalf("findings on a good night:\n%v", f)
	}
}

func TestTornLastLine(t *testing.T) {
	s := goodNight + `{"ts":"2026-12-22T21:34:00.000+05:30","seq":35,"boot":"b1","st`
	recs, probs := Parse([]byte(s), "x.jsonl")
	if len(recs) != 34 || len(probs) != 1 || !probs[0].Torn {
		t.Fatalf("recs %d probs %v", len(recs), probs)
	}
	// A bad line in the middle is not torn.
	s = strings.Replace(goodNight, `"seq":5,`, `"seq":5`, 1)
	_, probs = Parse([]byte(s), "x.jsonl")
	if len(probs) != 1 || probs[0].Torn {
		t.Fatalf("middle line: %v", probs)
	}
	// ReadDir and Tail on files.
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "2026-12-22.jsonl"), []byte(goodNight+`{"ts":`), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644)
	all, probs, err := ReadDir(dir)
	if err != nil || len(all) != 34 || len(probs) != 1 {
		t.Fatalf("ReadDir: %d %v %v", len(all), probs, err)
	}
	tl := &Tail{Dir: dir}
	got, _, _ := tl.Next()
	if len(got) != 34 {
		t.Fatalf("tail first: %d", len(got))
	}
	f, _ := os.OpenFile(filepath.Join(dir, "2026-12-22.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`"2026-12-22T21:40:00.000+05:30","seq":35,"boot":"b1","step":"S0","edge":"start"}` + "\n")
	f.Close()
	got, probs, _ = tl.Next()
	// The torn line was only unfinished: once its writer completes it, Tail returns it whole.
	if len(got) != 1 || len(probs) != 0 {
		t.Fatalf("tail second: %d %v", len(got), probs)
	}
}

func lines(s string, f func(l string) string) string {
	var out []string
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if r := f(l); r != "" {
			out = append(out, r)
		}
	}
	return strings.Join(out, "\n") + "\n"
}

func expect(t *testing.T, name string, recs []Rec, check string) {
	t.Helper()
	f := Check(recs)
	for _, x := range f {
		if x.Check == check {
			return
		}
	}
	t.Errorf("%s: no %s finding; got %v", name, check, f)
}

func TestChecksCatchBadTraces(t *testing.T) {
	// seq going backwards inside one boot
	s := strings.Replace(goodNight, `"seq":12,`, `"seq":3,`, 1)
	expect(t, "seq back", mustParse(t, s), CheckSeq)

	// a failed end without a reason
	s = strings.Replace(goodNight, `"step":"S7a","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY25-26","outcome":"ok"`, `"step":"S7a","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY25-26","outcome":"fail"`, 1)
	expect(t, "no reason", mustParse(t, s), CheckReasons)

	// unknown outcome
	s = strings.Replace(goodNight, `"outcome":"skip","reason":"no_year_step"`, `"outcome":"maybe","reason":"x"`, 1)
	expect(t, "unknown outcome", mustParse(t, s), CheckReasons)

	// guards (S6) after the snapshot step is fine, but the transfer before the guards is not
	s = lines(goodNight, func(l string) string {
		if strings.Contains(l, `"step":"S6"`) {
			return ""
		}
		return l
	})
	expect(t, "guards missing", mustParse(t, s), CheckOrder)

	// S3 after S5
	s = strings.Replace(goodNight, `"seq":11,"boot":"b1","step":"S5"`, `"seq":11,"boot":"b1","step":"S3"`, 1)
	expect(t, "order", mustParse(t, s), CheckOrder)

	// two reruns in one pass
	extra := `{"ts":"2026-12-22T21:33:20.500+05:30","seq":26,"boot":"b1","step":"S7c","edge":"start","occ":"nas@2026-12-22T21:30","fy":"FY26-27"}
{"ts":"2026-12-22T21:33:20.600+05:30","seq":26,"boot":"b1","step":"S7c","edge":"end","occ":"nas@2026-12-22T21:30","fy":"FY26-27","outcome":"ok"}`
	s = lines(goodNight, func(l string) string {
		if strings.Contains(l, `"seq":26,`) {
			return l + "\n" + strings.ReplaceAll(extra, `"seq":26,`, `"seq":26,`)
		}
		return l
	})
	recs := mustParse(t, s)
	// renumber so seq stays strictly rising
	for i := range recs {
		recs[i].Seq = int64(i + 1)
	}
	expect(t, "two reruns", recs, CheckRerun)

	// an end with no start
	s = lines(goodNight, func(l string) string {
		if strings.Contains(l, `"step":"S4","edge":"start"`) {
			return ""
		}
		return l
	})
	expect(t, "unpaired", mustParse(t, s), CheckPairs)

	// unknown step
	s = strings.Replace(goodNight, `"step":"S8","edge":"start"`, `"step":"S11","edge":"start"`, 1)
	expect(t, "unknown step", mustParse(t, s), CheckFormat)
}

// A flow stopped early (clock wrong) may skip the later chain steps without a finding, and a new boot
// starts its seq again.
func TestStoppedFlowAndNewBoot(t *testing.T) {
	s := `{"ts":"2026-12-22T21:30:01.000+05:30","seq":1,"boot":"b1","step":"S1","edge":"start","occ":"o1"}
{"ts":"2026-12-22T21:30:01.100+05:30","seq":2,"boot":"b1","step":"S1","edge":"end","occ":"o1","outcome":"ok"}
{"ts":"2026-12-22T21:30:01.200+05:30","seq":3,"boot":"b1","step":"S2","edge":"start","occ":"o1"}
{"ts":"2026-12-22T21:30:01.300+05:30","seq":4,"boot":"b1","step":"S2","edge":"end","occ":"o1","outcome":"stop","reason":"clock_wrong"}
{"ts":"2026-12-22T21:30:01.400+05:30","seq":5,"boot":"b1","step":"S10","edge":"start","occ":"o1"}
{"ts":"2026-12-22T21:30:01.500+05:30","seq":6,"boot":"b1","step":"S10","edge":"end","occ":"o1","outcome":"ok"}
{"ts":"2026-12-22T22:00:00.000+05:30","seq":1,"boot":"b2","step":"W1","edge":"start"}
{"ts":"2026-12-22T22:00:00.100+05:30","seq":2,"boot":"b2","step":"W1","edge":"end","outcome":"ok"}
`
	if f := Check(mustParse(t, s)); len(f) != 0 {
		t.Fatalf("findings: %v", f)
	}
}

// The product's start-up cleanup: S3 alone under occ "startup", boot = machine boot ID + PID + start time,
// occ of runs = target@scheduled_for.
func TestStartupCleanupException(t *testing.T) {
	s := `{"ts":"2026-12-22T20:00:00.000+05:30","seq":1,"boot":"b0f3-4242-20261222T200000","step":"S3","edge":"start","occ":"startup"}
{"ts":"2026-12-22T20:00:01.000+05:30","seq":2,"boot":"b0f3-4242-20261222T200000","step":"S3","edge":"end","occ":"startup","outcome":"ok","data":{"deleted":[]}}
{"ts":"2026-12-22T21:30:01.000+05:30","seq":3,"boot":"b0f3-4242-20261222T200000","step":"S1","edge":"start","occ":"nas@2026-12-22T21:30:00+05:30"}
{"ts":"2026-12-22T21:30:01.100+05:30","seq":4,"boot":"b0f3-4242-20261222T200000","step":"S1","edge":"end","occ":"nas@2026-12-22T21:30:00+05:30","outcome":"ok"}
`
	if f := Check(mustParse(t, s)); len(f) != 0 {
		t.Fatalf("start-up cleanup reported: %v", f)
	}
	// Any other step under occ "startup" is a breach.
	bad := s + `{"ts":"2026-12-22T21:31:00.000+05:30","seq":5,"boot":"b0f3-4242-20261222T200000","step":"S4","edge":"start","occ":"startup"}
`
	expect(t, "S4 under startup", mustParse(t, bad), CheckOrder)
	// Without the startup occ, S3 alone still lacks S1.
	plain := strings.ReplaceAll(s, `"occ":"startup"`, `"occ":"nas@x"`)
	expect(t, "S3 without S1", mustParse(t, plain), CheckOrder)
}
