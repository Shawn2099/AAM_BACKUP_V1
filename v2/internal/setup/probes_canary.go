package setup

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"aam/internal/cloud"
	"aam/internal/core/faults"
	"aam/internal/core/target"
	"aam/internal/rclone"
)

// Canary naming and payload (spec 20 s6.9 step 5). The prefix is carried by no data file.
const (
	canaryPrefix   = ".aam-install-canary-"
	canarySuffix   = ".tmp"
	canaryRandLen  = 8
	canaryAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	canaryNameTry  = 3 // create attempts when a generated name already exists
)

var canaryPayload = []byte("aam install write canary\n")

// gcsProbeObject is the zero-byte marker object written under the cloud root (spec 20 s6.9 step 6).
const (
	gcsProbeObject = ".aam-install-probe"
	gcsProbeLocal  = "install-probe.json"
)

// probeStopGrace matches app.StopGrace. Setup sits below app in the layer order and must not import it.
const probeStopGrace = 20 * time.Second

// nasRefusedCodes are the Win32 error codes that mean the NAS refused the canary (AAM-NAS-03):
// access denied, write protected (read-only share), and the logon and account failures.
var nasRefusedCodes = map[syscall.Errno]bool{
	5:    true, // ERROR_ACCESS_DENIED
	19:   true, // ERROR_WRITE_PROTECT
	86:   true, // ERROR_INVALID_PASSWORD
	1326: true, // ERROR_LOGON_FAILURE
	1327: true, // ERROR_ACCOUNT_RESTRICTION
	1331: true, // ERROR_ACCOUNT_DISABLED
	1907: true, // ERROR_PASSWORD_EXPIRED
}

// CanaryFS is the file surface of the NAS write canary (SET-110..114). OSCanaryFS is the
// real implementation; tests wrap it to inject faults and record operations.
type CanaryFS interface {
	Create(path string, data []byte) error // exclusive create; never overwrites
	ReadFile(path string) ([]byte, error)
	Remove(path string) error
	ReadDir(dir string) ([]string, error)
}

// OSCanaryFS is the real CanaryFS over the os package.
type OSCanaryFS struct{}

// Create writes data to a new file. O_EXCL makes it refuse any existing name, so the canary can
// never overwrite data. A failed write removes the partial file it just created (best effort).
func (OSCanaryFS) Create(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}

// ReadFile returns the whole content of the named file.
func (OSCanaryFS) ReadFile(path string) ([]byte, error) { return os.ReadFile(path) }

// Remove deletes the named file.
func (OSCanaryFS) Remove(path string) error { return os.Remove(path) }

// ReadDir returns the entry names of dir.
func (OSCanaryFS) ReadDir(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}

// CanaryResult is the outcome of the NAS write canary.
type CanaryResult struct {
	Fault    string // "" when the canary passed; AAM-NAS-03 or AAM-NAS-07 otherwise
	File     string // canary file name created in the share folder
	Leftover string // file left behind when create succeeded and delete failed
	Warn     string
	Skipped  bool // NAS off: no create attempted
}

// GCSProbeResult is the outcome of the GCS auth probe.
type GCSProbeResult struct {
	Fault string // AAM-CLD-01..07 (AAM-TOOL-03 when rclone cannot be run) or "" when the probe passed
	Warn  string // WARN text (for example the object left behind by a failed delete)
}

// RunNASCanary creates, reads back and deletes one uniquely named file under root (SET-110..113).
// Only the new name is ever written or removed; no existing entry is listed for deletion or overwritten.
// Create refused (access denied, read-only share, logon) is AAM-NAS-03; any other create failure, a
// read-back failure or a read-back mismatch is AAM-NAS-07. A failed delete after a successful create is
// not a fault: Leftover and Warn name the file. Reachability is checked by RunProbes, not here.
func RunNASCanary(d ProbeDeps, root string) CanaryResult {
	fsys := d.FS
	if fsys == nil {
		fsys = OSCanaryFS{}
	}
	if strings.TrimSpace(root) == "" {
		return CanaryResult{Fault: faults.CodeNAS07, Warn: faults.CodeNAS07 + ": no NAS folder given for the write canary"}
	}

	name, err := createCanary(fsys, root)
	res := CanaryResult{File: name}
	if err != nil {
		res.Fault = canaryCreateFault(err)
		res.Warn = canaryFaultWarn(res.Fault, root)
		return res
	}

	p := canaryPath(root, name)
	got, rerr := fsys.ReadFile(p)
	if rerr != nil || !bytes.Equal(got, canaryPayload) {
		res.Fault = faults.CodeNAS07
		res.Warn = canaryFaultWarn(res.Fault, root)
	}
	if rmErr := fsys.Remove(p); rmErr != nil {
		res.Leftover = name
		res.Warn = joinWarn(res.Warn, fmt.Sprintf("AAM Backup could not delete the test file %s from %s. Delete it manually.", name, root))
	}
	return res
}

// createCanary exclusively creates the canary file under root, retrying with a new name when the
// generated name already exists. It returns the last name tried.
func createCanary(fsys CanaryFS, root string) (string, error) {
	var name string
	var err error
	for attempt := 0; attempt < canaryNameTry; attempt++ {
		if name, err = newCanaryName(); err != nil {
			return "", err
		}
		err = fsys.Create(canaryPath(root, name), canaryPayload)
		if !errors.Is(err, fs.ErrExist) {
			return name, err
		}
	}
	return name, err
}

// newCanaryName returns .aam-install-canary-<random8>.tmp, the random part drawn from crypto/rand.
func newCanaryName() (string, error) {
	var out [canaryRandLen]byte
	var b [1]byte
	for i := range out {
		for {
			if _, err := rand.Read(b[:]); err != nil {
				return "", err
			}
			if int(b[0]) < 248 { // 248 = 4 * 62: rejecting above keeps the symbols uniform
				break
			}
		}
		out[i] = canaryAlphabet[int(b[0])%len(canaryAlphabet)]
	}
	return canaryPrefix + string(out[:]) + canarySuffix, nil
}

// canaryPath joins a UNC or drive folder and a file name with a backslash.
func canaryPath(root, name string) string {
	return strings.TrimRight(root, `\/`) + `\` + name
}

// canaryCreateFault maps a failed create to AAM-NAS-03 (refused) or AAM-NAS-07 (path, share, network).
func canaryCreateFault(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return faults.CodeNAS03
	}
	var en syscall.Errno
	if errors.As(err, &en) && nasRefusedCodes[en] {
		return faults.CodeNAS03
	}
	return faults.CodeNAS07
}

// canaryFaultWarn is the WARN text for a canary fault. It names no credential and no stderr text.
func canaryFaultWarn(code, root string) string {
	if code == faults.CodeNAS03 {
		return fmt.Sprintf("%s: The NAS did not accept the test file. AAM Backup can lose the right to write to %s.", code, root)
	}
	return fmt.Sprintf("%s: AAM Backup could not write the test file to the NAS share or path %s", code, root)
}

func joinWarn(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// RunGCSProbe runs lsjson on the cloud root, then a zero-byte marker copyto and deletefile (SET-115..118).
// It touches nothing else: no sync, no copy of data, no listing beyond depth 1. A key that cannot be
// loaded is AAM-CLD-04; a refused listing maps through the rclone transport classifier (AAM-CLD-01..03,
// 06, 07); a listing that fails with no recognised text is AAM-CLD-01. A refused marker write is
// AAM-CLD-05 (or the classifier's code). A failed marker delete is only a Warn naming the object.
// An exit 3 on the listing is a prefix that does not exist yet and passes.
func RunGCSProbe(ctx context.Context, d ProbeDeps, g *cloud.GCS, scratch string) GCSProbeResult {
	if g == nil {
		return GCSProbeResult{Fault: faults.CodeCLD04}
	}
	if err := g.Prepare(ctx, d.Log, target.PrepareOptions{}); err != nil {
		return GCSProbeResult{Fault: faults.CodeCLD04}
	}
	env := g.Env()
	redact := g.RedactValues()
	root := g.Root()
	tool := rclone.NewTool(d.RcloneExe, d.Now, probeStopGrace, d.Log).WithProxy(d.Proxy)

	largs, err := rclone.BuildProbe(rclone.KindGCS, root, scratch)
	if err != nil {
		return GCSProbeResult{Fault: faults.CodeTOOL03}
	}
	lres, err := tool.Run(ctx, rclone.Request{
		Step: "probe", Args: largs, Env: env, RunDir: scratch, Limit: rclone.StepLimitProbe, Redact: redact,
	})
	if err != nil {
		return GCSProbeResult{Fault: faults.CodeTOOL03}
	}
	if code := gcsStepFault(lres); code != "" {
		return GCSProbeResult{Fault: code}
	}
	if lres.Exit != 0 && lres.Exit != 3 {
		return GCSProbeResult{Fault: faults.CodeCLD01}
	}

	local := filepath.Join(scratch, gcsProbeLocal)
	if err := os.WriteFile(local, nil, 0o600); err != nil {
		return GCSProbeResult{Fault: faults.CodeTOOL03}
	}
	defer func() { _ = os.Remove(local) }()

	dst := root + "/" + gcsProbeObject
	wargs, err := rclone.BuildProbeObjectWrite(rclone.KindGCS, local, dst, scratch)
	if err != nil {
		return GCSProbeResult{Fault: faults.CodeTOOL03}
	}
	wres, err := tool.Run(ctx, rclone.Request{
		Step: "probe_object", Args: wargs, Env: env, RunDir: scratch, Limit: rclone.StepLimitMarker, Redact: redact,
	})
	if err != nil {
		return GCSProbeResult{Fault: faults.CodeTOOL03}
	}
	if code := gcsStepFault(wres); code != "" {
		return GCSProbeResult{Fault: code}
	}
	if wres.Exit != 0 {
		return GCSProbeResult{Fault: faults.CodeCLD05}
	}

	res := GCSProbeResult{}
	deleted := false
	if dargs, err := rclone.BuildProbeObjectDelete(rclone.KindGCS, dst, scratch); err == nil {
		dres, derr := tool.Run(ctx, rclone.Request{
			Step: "probe_object_delete", Args: dargs, Env: env, RunDir: scratch, Limit: rclone.StepLimitMarker, Redact: redact,
		})
		deleted = derr == nil && dres.SpawnErr == nil && dres.Killed == "" && dres.Exit == 0
	}
	if !deleted {
		res.Warn = fmt.Sprintf("AAM Backup wrote the test file %s but could not delete it. Delete it from the cloud storage.", dst)
	}
	return res
}

// gcsStepFault classifies one rclone step. It returns "" when the step did not fail in a way the
// transport classifier can name. A successful step is never classified, so stray warnings cannot fail it.
func gcsStepFault(res rclone.Result) string {
	if res.SpawnErr != nil {
		return faults.CodeTOOL03
	}
	if res.Killed != "" {
		return faults.CodeCLD01
	}
	if res.Exit == 0 {
		return ""
	}
	return rclone.TransportFault(rclone.KindGCS, res.Summary.FinalAttemptErrors, res.StderrLines).Code
}
