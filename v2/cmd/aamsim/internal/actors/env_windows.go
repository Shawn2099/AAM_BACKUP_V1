//go:build sim && windows

// Package actors holds the H3 actors of the harness (HARNESS.md section 3): NAS, cloud, mail, internet
// time, server and operator. Each changes only the world around the program, through the real Windows
// mechanism, records what it creates in the cleanup ledger first, writes every input to the journal and
// every output it observes to the lane's observed log.
package actors

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"aam/cmd/aamsim/internal/win"
	"aam/internal/sim/journal"
	"aam/internal/sim/labfile"
	"aam/internal/sim/ledger"
	"aam/internal/sim/scenario"
	"aam/internal/sim/timeline"
)

// Env is what every actor shares.
type Env struct {
	Plan    labfile.Plan
	Sc      *scenario.Scenario
	Ledger  *ledger.Ledger
	Now     func() time.Time // true lab time
	Journal *journal.Writer
	Obs     *Observer
	Log     func(format string, args ...any)
	// Dry: no product is installed (the lane plays against nothing or a stand-in).
	Dry bool
	// Admin: the harness runs elevated; actors needing it refuse with a clear note otherwise.
	Admin   bool
	Secrets *Secrets
	// After schedules fn at a lab time on the controller's queue (it is also a real-speed point of the
	// time-lapse controller).
	After func(at time.Time, name string, fn func())
	// Exe is the harness's own executable (helper processes such as the disk load are started from it).
	Exe string
}

// ErrNeedsAdmin is returned by actions that need an elevated harness.
var ErrNeedsAdmin = errors.New("needs an elevated harness (administrator): not done")

// ErrNeedsProduct is returned by actions on the product in a dry run.
var ErrNeedsProduct = errors.New("needs the installed lab product: not done in a dry run")

// Note writes an input (something the world did) to the journal.
func (e *Env) Note(actor, text string) {
	if e.Journal != nil {
		_, _ = e.Journal.AppendSync(journal.Rec{Op: journal.OpNote, T: e.Now(), Actor: actor, Note: text})
	}
	e.logf("%s: %s", actor, text)
}

// Out records an observed output.
func (e *Env) Out(actor, text string) {
	if e.Obs != nil {
		e.Obs.Add(timeline.Observed{T: e.Now(), Real: time.Now(), Actor: actor, Text: text})
	}
	e.logf("observed %s: %s", actor, text)
}

func (e *Env) logf(f string, a ...any) {
	if e.Log != nil {
		e.Log(f, a...)
	}
}

// Make records an intent in the ledger, runs fn, and marks the entry done or failed.
func (e *Env) Make(kind, name string, params map[string]string, fn func() error) error {
	seq, err := e.Ledger.Intent(kind, name, params)
	if err != nil {
		return err
	}
	if err := fn(); err != nil {
		_ = e.Ledger.Mark(seq, ledger.Failed, err.Error())
		return err
	}
	return e.Ledger.Mark(seq, ledger.Done, "")
}

// Undone marks every outstanding entry of kind and name undone (after the actor reverted it itself).
func (e *Env) Undone(kind, name, note string) {
	es, err := ledger.Read(e.Ledger.Path())
	if err != nil {
		return
	}
	for _, x := range ledger.Outstanding(es) {
		if x.Kind == kind && x.Name == name {
			_ = e.Ledger.Mark(x.Seq, ledger.Undone, note)
		}
	}
}

// ---------- observed outputs ----------

// Observer appends observed outputs to a JSON-lines file.
type Observer struct {
	mu   sync.Mutex
	path string
	f    *os.File
}

// OpenObserver opens (appends to) the lane's observed log.
func OpenObserver(path string) (*Observer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &Observer{path: path, f: f}, nil
}

// Add appends one record.
func (o *Observer) Add(x timeline.Observed) {
	o.mu.Lock()
	defer o.mu.Unlock()
	b, _ := json.Marshal(x)
	_, _ = o.f.Write(append(b, '\n'))
	_ = o.f.Sync()
}

// Close closes the file.
func (o *Observer) Close() error { return o.f.Close() }

// ReadObserved reads an observed log; a torn last line is skipped.
func ReadObserved(path string) ([]timeline.Observed, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []timeline.Observed
	for _, ln := range splitLines(b) {
		var x timeline.Observed
		if json.Unmarshal(ln, &x) == nil {
			out = append(out, x)
		}
	}
	return out, nil
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				out = append(out, b[start:i])
			}
			start = i + 1
		}
	}
	return out
}

// ---------- lab secrets ----------

// Secrets are the lane's generated passwords. They live in the lane's secrets folder, readable only by
// Administrators and SYSTEM, never in the repository, a log or the journal.
type Secrets struct {
	NASPassword   string `json:"nas_password"`
	NAS2Password  string `json:"nas2_password"` // the other user of the login clash
	MailUser      string `json:"mail_user"`
	MailPassword  string `json:"mail_password"`
	DashboardPass string `json:"dashboard_admin_password"` // set by the lab install (H2); the operator logs in with it
}

// SecretsFile is the file name in Plan.Secrets.
const SecretsFile = "lab_secrets.json"

func randPass() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	// Letters and digits only: the password passes through cmd.exe and PowerShell (no "!", "%", quotes).
	return "Aa1x" + hex.EncodeToString(b)
}

// LoadOrMakeSecrets reads the lane's secrets or makes them, restricting the folder when elevated.
func LoadOrMakeSecrets(p labfile.Plan, admin bool) (*Secrets, error) {
	f := filepath.Join(p.Secrets, SecretsFile)
	if b, err := os.ReadFile(f); err == nil {
		var s Secrets
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		return &s, nil
	}
	if err := os.MkdirAll(p.Secrets, 0o700); err != nil {
		return nil, err
	}
	if admin {
		if err := win.RestrictToAdmins(p.Secrets); err != nil {
			return nil, fmt.Errorf("restricting %s: %w", p.Secrets, err)
		}
	}
	s := &Secrets{NASPassword: randPass(), NAS2Password: randPass(), MailUser: "aamlab-" + strings.ToLower(p.Short) + "@lab.invalid", MailPassword: randPass(), DashboardPass: randPass()}
	return s, s.Save(p)
}

// Save writes the secrets.
func (s *Secrets) Save(p labfile.Plan) error {
	b, _ := json.MarshalIndent(s, "", "  ")
	return labfile.WriteAtomic(filepath.Join(p.Secrets, SecretsFile), b)
}

func hoursOf(e scenario.Event) time.Duration {
	return time.Duration(e.ParamFloat("hours", 0) * float64(time.Hour))
}

func itoa(i int) string { return strconv.Itoa(i) }
