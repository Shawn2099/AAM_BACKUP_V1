package cli

import (
	"context"
	"errors"
	"log/slog"

	"aam/internal/config"
	"aam/internal/core/faults"
	"aam/internal/doctor"
	"aam/internal/nas"
	"aam/internal/secrets"
	"aam/internal/setup"
)

// liveNASProbe is the production doctor.NASProbe. It reuses setup's probe code, so doctor and the install probes
// treat the NAS the same way: port 445 is checked without a wake, and the write probe is the install canary (one
// uniquely named temp file created, read back and deleted under nas.path, never an existing entry).
type liveNASProbe struct {
	path string
	user string
	sec  *secrets.Store
	deps setup.ProbeDeps
}

func newLiveNASProbe(cfg *config.Config, sec *secrets.Store, log *slog.Logger) *liveNASProbe {
	return &liveNASProbe{path: cfg.NAS.Path, user: cfg.NAS.Username, sec: sec, deps: setup.ProbeDeps{Log: log}}
}

// nasPassword serves the stored NAS password to nas.connect and refuses every other name.
type nasPassword struct{ sec *secrets.Store }

func (p nasPassword) Get(name string) (string, error) {
	if name != secrets.NameNASPassword {
		return "", secrets.ErrUnknownName
	}
	if p.sec == nil {
		return "", secrets.ErrNotFound
	}
	return p.sec.Get(name)
}

func (n *liveNASProbe) Connect(ctx context.Context) error {
	var sg nas.SecretGetter // stays nil for the service identity
	if n.user != "" {
		sg = nasPassword{sec: n.sec}
	}
	err := setup.ProbeNASConnect(ctx, n.deps, n.path, n.user, sg)
	switch setup.ProbeFaultCode(err) {
	case faults.CodeNAS01:
		return doctor.ErrNASOff
	case faults.CodeNAS03:
		return doctor.ErrNASRefused
	}
	return err
}

func (n *liveNASProbe) WriteProbe(ctx context.Context) (doctor.NASWriteResult, error) {
	if err := ctx.Err(); err != nil {
		return doctor.NASWriteResult{}, err
	}
	res := setup.RunNASCanary(n.deps, n.path)
	out := doctor.NASWriteResult{File: res.File, Leftover: res.Leftover}
	switch res.Fault {
	case "":
		return out, nil
	case faults.CodeNAS03:
		return out, doctor.ErrNASRefused
	}
	return out, errors.New(res.Fault)
}
