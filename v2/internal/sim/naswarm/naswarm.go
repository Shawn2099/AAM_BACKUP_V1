//go:build sim

// Package naswarm warms up the NAS stand-in's share before the NAS actor reports it on.
//
// The stand-in NAS is a share reached at a TEST-NET-1 address added to this machine's Loopback
// Pseudo-Interface. On the trial box (Server 2016) SMB/NTLM logins to such an address fail with Win32 86
// ("the network password is not correct") for a while after the address first appears, although the same
// user and password work at once through \\127.0.0.1. The cold period varied from 8 s to about 3 minutes
// and looks like a machine-wide refresh about every 180 s (four fresh addresses all became good at the same
// second); a connect by the local name first did not shorten it, and an address removed and re-added 21
// minutes later was cold again (only a 5 s gap stayed warm). So the warm-up below cannot keep the product
// from racing a cold address: the port answers as soon as the address exists, and Windows Firewall does not
// filter loopback (tools/harness/nas_warm_probe, 2026-12-04). It is kept as a check that names the night a
// LAB FAULT; the owner moved the lab NAS lanes to the real NAS (L00d, lab.nas = "remote"). A real NAS is a
// separate machine, where this does not happen, so this is a harness matter: the actor connects as the NAS
// user, first by the local name and then by the address, retrying the address within a bounded time,
// disconnects both, and only then reports "NAS on".
//
// Windows Firewall does not filter traffic to the machine's own addresses, so port 445 cannot be kept closed
// while the address exists: the actor warms the address once when the lane process starts (the product is
// stopped then) and checks it again at every power-on.
package naswarm

import (
	"errors"
	"fmt"
	"time"
)

// Connector logs on to a share as the NAS user and drops the connection again.
type Connector interface {
	Connect(unc string) error
	Disconnect(unc string) error
}

// Defaults of Options. The warm-up comes after the scenario's boot delay (40 s by default) and adds to it;
// boot delay plus DefaultLimit stays well inside the product's 900 s wake timeout.
const (
	DefaultLimit = 5 * time.Minute
	DefaultEvery = 5 * time.Second
)

// Options of Warm.
type Options struct {
	Local  string        // \\127.0.0.1\<share>
	Remote string        // \\<stand-in address>\<share>
	Limit  time.Duration // how long the address form is retried; 0: DefaultLimit
	Every  time.Duration // gap between address attempts; 0: DefaultEvery
	Now    func() time.Time
	Sleep  func(time.Duration)
}

// Attempt is one connect.
type Attempt struct {
	UNC string        `json:"unc"`
	At  time.Duration `json:"at_ns"` // since the warm-up began
	Err string        `json:"err,omitempty"`
}

// Result of a warm-up.
type Result struct {
	OK       bool          `json:"ok"`        // the address form succeeded within the limit
	FirstTry bool          `json:"first_try"` // ... on its first attempt
	LocalErr string        `json:"local_err"` // the local-name connect's error ("" when it worked)
	Tries    int           `json:"tries"`     // address-form attempts
	Took     time.Duration `json:"took_ns"`   // from the first connect to the address form's success or the limit
	Err      string        `json:"err"`       // the last address-form error when !OK
	Attempts []Attempt     `json:"attempts"`  // every connect, in order
	DropErrs []string      `json:"drop_errs"` // disconnect errors
}

// Summary is one line for the observed trace.
func (r Result) Summary() string {
	local := "ok"
	if r.LocalErr != "" {
		local = r.LocalErr
	}
	if r.OK {
		return fmt.Sprintf("warm-up ok in %v (%d address attempt(s), first try %v; local name %s)", r.Took.Round(time.Second), r.Tries, r.FirstTry, local)
	}
	return fmt.Sprintf("warm-up FAILED after %v (%d address attempt(s), last error %s; local name %s)", r.Took.Round(time.Second), r.Tries, r.Err, local)
}

// Warm connects by the local name, then by the address until it succeeds or the limit passes, then
// disconnects both. It never returns early on a local-name failure: the address form is what the product
// uses, and it is judged on its own.
func Warm(c Connector, o Options) Result {
	if o.Limit <= 0 {
		o.Limit = DefaultLimit
	}
	if o.Every <= 0 {
		o.Every = DefaultEvery
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Sleep == nil {
		o.Sleep = time.Sleep
	}
	var r Result
	t0 := o.Now()
	try := func(unc string) error {
		err := c.Connect(unc)
		a := Attempt{UNC: unc, At: o.Now().Sub(t0)}
		if err != nil {
			a.Err = err.Error()
		}
		r.Attempts = append(r.Attempts, a)
		return err
	}
	localUp := false
	if err := try(o.Local); err != nil {
		r.LocalErr = err.Error()
	} else {
		localUp = true
	}
	deadline := t0.Add(o.Limit)
	for {
		r.Tries++
		err := try(o.Remote)
		if err == nil {
			r.OK, r.FirstTry, r.Err = true, r.Tries == 1, ""
			r.Took = o.Now().Sub(t0)
			if derr := c.Disconnect(o.Remote); derr != nil {
				r.DropErrs = append(r.DropErrs, o.Remote+": "+derr.Error())
			}
			break
		}
		r.Err = err.Error()
		if !o.Now().Add(o.Every).Before(deadline) {
			r.Took = o.Now().Sub(t0)
			break
		}
		o.Sleep(o.Every)
	}
	if localUp {
		if derr := c.Disconnect(o.Local); derr != nil {
			r.DropErrs = append(r.DropErrs, o.Local+": "+derr.Error())
		}
	}
	return r
}

// Steps are the power-on steps of the NAS actor, in the order PowerOn calls them.
type Steps struct {
	ShareUp func() error  // the share exists (the file service is up)
	IPUp    func() error  // the stand-in address exists: from here port 445 answers
	Warm    func() Result // Warm, as the NAS user (as SYSTEM, like the product)
	// Open marks the NAS on and reports "NAS on". It is called only after the warm-up, also when the
	// warm-up failed (the NAS is up; the failure is a lab fault, reported by the caller).
	Open func(Result)
}

// ErrStep wraps a step that failed before the warm-up.
var ErrStep = errors.New("NAS power-on step failed")

// PowerOn runs the steps in order: share, address, warm-up, open. A failed share or address step stops
// it before anything is reported on.
func PowerOn(s Steps) (Result, error) {
	if err := s.ShareUp(); err != nil {
		return Result{}, fmt.Errorf("%w: share: %v", ErrStep, err)
	}
	if err := s.IPUp(); err != nil {
		return Result{}, fmt.Errorf("%w: address: %v", ErrStep, err)
	}
	r := s.Warm()
	s.Open(r)
	return r, nil
}
