package nas

import (
	"fmt"
	"log/slog"

	"aam/internal/core/faults"
	"aam/internal/core/target"
	"aam/internal/winsys"
)

// secretNASPassword is the secrets-store name of the NAS password (spec 12 s6.4).
const secretNASPassword = "nas_password"

// win32SessionCredentialConflict is ERROR_SESSION_CREDENTIAL_CONFLICT (1219): the host already
// holds a connection to the share with other credentials (spec 12 s6.4 step 4).
const win32SessionCredentialConflict = 1219

// RedactValues returns the secret strings that command logs must mask (target.Target,
// decision D-045). The NAS password lives here, so this is the owner of the list. It is
// empty until a Prepare has read a password, and empty again after a service-identity Prepare.
func (s *SMB) RedactValues() []string {
	s.secretMu.Lock()
	defer s.secretMu.Unlock()
	if s.password == "" {
		return nil
	}
	return []string{s.password}
}

// setPassword records the password of the current connect so RedactValues masks it. It is set
// as soon as the password is read, before WNet is called, so an early log line is masked too.
func (s *SMB) setPassword(pw string) {
	s.secretMu.Lock()
	defer s.secretMu.Unlock()
	s.password = pw
}

// connect is the connect half of Prepare (s6.4). The password goes only into the
// WNetAddConnection2W call; it never reaches argv, env, logs or errors.
func (s *SMB) connect(log *slog.Logger) error {
	log = log.With("event", "nas_connect", "share", s.shareRoot)
	explicit := s.opts.Username != ""
	user, pw := "", ""
	if explicit {
		if s.deps.Secrets == nil {
			return &target.FaultError{Code: faults.CodeSYS14, Retryable: false, Detail: "NAS password could not be read (no secrets store)"}
		}
		p, err := s.deps.Secrets.Get(secretNASPassword)
		if err != nil {
			s.setPassword("")
			log.Error("nas_connect", "result", "fault", "code", faults.CodeSYS14, "err", err.Error())
			return &target.FaultError{Code: faults.CodeSYS14, Retryable: false, Detail: "NAS password could not be read"}
		}
		if p == "" {
			s.setPassword("")
			log.Error("nas_connect", "result", "fault", "code", faults.CodeNAS03)
			return &target.FaultError{Code: faults.CodeNAS03, Retryable: false, Detail: "no NAS password stored"}
		}
		s.setPassword(p)
		user, pw = s.LoginUser(), p
	} else {
		s.setPassword("")
	}

	err := s.deps.WNet.Add(s.shareRoot, user, pw, explicit)
	if err == nil {
		log.Info("nas_connect", "result", "ok")
		return nil
	}
	code, hasCode := winsys.ErrnoOf(err)
	if hasCode && code == win32SessionCredentialConflict {
		log.Info("nas_connect", "result", "conflict_cancel", "win32", code)
		if cerr := s.deps.WNet.Cancel(s.shareRoot, true); cerr != nil {
			log.Warn("nas_connect", "result", "cancel_error", "win32", winCode(cerr))
		}
		err = s.deps.WNet.Add(s.shareRoot, user, pw, explicit)
		if err == nil {
			log.Info("nas_connect", "result", "ok")
			return nil
		}
		code, hasCode = winsys.ErrnoOf(err)
	}
	if !hasCode {
		log.Error("nas_connect", "result", "fault", "code", faults.CodeNAS07)
		return &target.FaultError{Code: faults.CodeNAS07, Retryable: true, Detail: "WNet error without a Win32 code"}
	}
	fault, retry := MapWNetError(code)
	log.Error("nas_connect", "result", "fault", "win32", code, "code", fault)
	return &target.FaultError{Code: fault, Retryable: retry, Detail: fmt.Sprintf("WNet error %d", code)}
}

// winCode returns the Win32 code of err for logging, or 0 when it has none.
func winCode(err error) uint32 {
	code, _ := winsys.ErrnoOf(err)
	return code
}

// MapWNetError maps a WNetAddConnection2W Win32 code to its fault and retryability (spec 12
// s6.5). Codes not listed map to AAM-NAS-07 retryable.
func MapWNetError(code uint32) (fault string, retryable bool) {
	switch code {
	case 5, 86, 1326, 1327, 1328, 1329, 1330, 1331, 1385, 1907, 1909, 1244, 1311:
		return faults.CodeNAS03, false
	case 1219:
		return faults.CodeNAS04, false
	case 53, 1231, 1232, 1203, 1222:
		return faults.CodeNAS01, true
	case 67, 64, 59, 58, 121, 1208, 1200, 2202:
		return faults.CodeNAS07, true
	default:
		return faults.CodeNAS07, true
	}
}
