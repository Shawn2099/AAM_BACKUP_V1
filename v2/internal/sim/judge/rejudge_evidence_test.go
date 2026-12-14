//go:build sim

package judge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"aam/internal/sim/journal"
)

// TestRejudgeEvidenceOffenders re-reads the offenders of a lane's saved judge-dayNN-<target>.json files with
// the current rename tracking (journal.RenamedTo from the version's last_seen). It needs the lane's evidence
// copied to a folder: AAM_REJUDGE_DIR holds journal.jsonl, and the lane's results (judge-day*.json and
// judge-ledger-<target>.json) are in AAM_REJUDGE_DIR/results or in the folder itself. It prints, per night
// and check, how many offenders have a rename after last_seen (kept by rename, if the content is at the new
// name) and which have none (a real loss, or a case the judge still cannot explain). It cannot judge the
// content at the new name: the saved destination trees of past nights no longer exist; that is a hash check
// on the final tree (see the lane triage of 2026-12-05). Skipped without the variable.
func TestRejudgeEvidenceOffenders(t *testing.T) {
	dir := os.Getenv("AAM_REJUDGE_DIR")
	if dir == "" {
		t.Skip("AAM_REJUDGE_DIR not set")
	}
	j, err := journal.Load(filepath.Join(dir, "journal.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	res := dir
	if _, err := os.Stat(filepath.Join(dir, "results")); err == nil {
		res = filepath.Join(dir, "results")
	}
	seen := regexp.MustCompile(`last seen (\S+?)\)`)
	files, _ := filepath.Glob(filepath.Join(res, "judge-day*-*.json"))
	sort.Strings(files)
	type key struct{ target, check string }
	total := map[key][2]int{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var r Result
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatal(err)
		}
		target := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "judge-day"), ".json")
		target = target[strings.Index(target, "-")+1:]
		led, _ := LoadLedger(filepath.Join(res, "judge-ledger-"+target+".json"))
		for _, c := range r.Checks {
			if c.Status != Fail || (c.Name != Deletions && c.Name != NothingLost) {
				continue
			}
			for _, o := range c.Offenders {
				var from time.Time
				if m := seen.FindStringSubmatch(o.Problem); m != nil {
					from, _ = time.Parse(time.RFC3339, m[1])
				} else if led != nil && len(o.Expected) > 0 {
					for _, e := range led.Entries {
						if e.Path == o.Path && e.SHA256 == o.Expected[0] && e.LastSeen.After(from) {
							from = e.LastSeen
						}
					}
				}
				now := j.RenamedTo(o.Path, from, r.End)
				old := j.RenamedTo(o.Path, time.Time{}, r.End)
				k := key{target, c.Name}
				v := total[k]
				v[0]++
				if len(now) > 0 {
					v[1]++
				}
				total[k] = v
				if len(now) == 0 {
					t.Logf("%s %s no rename after last_seen: %s (%s) [from the journal start: %v]", filepath.Base(f), c.Name, o.Path, o.Problem, old)
				}
			}
		}
	}
	for k, v := range total {
		t.Logf("%s %s: %d offenders, %d have a rename after last_seen", k.target, k.check, v[0], v[1])
		fmt.Printf("REJUDGE %s %s: %d offenders, %d have a rename after last_seen\n", k.target, k.check, v[0], v[1])
	}
}
