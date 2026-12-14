package winsys

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Default limits for the PowerShell calls. Creates were observed at 0.8-4.0 s plus about 1-2 s to start
// PowerShell; the create limit is generous because a create that is killed may still finish inside Windows
// and leave a snapshot whose ID we never saw.
const (
	DefaultSnapCreateLimit = 3 * time.Minute
	DefaultSnapQueryLimit  = 90 * time.Second
)

// ErrSnapQuery: a list, exists, delete or storage query failed (see the wrapped text).
var ErrSnapQuery = errors.New("winsys: snapshot query failed")

// VSS is the real Snapshots surface. The zero value uses Windows PowerShell 5.1, vssadmin and the Win32
// volume calls; the function fields exist so tests can script the tool output.
type VSS struct {
	PowerShell func(ctx context.Context, script string, env []string, limit time.Duration) ToolResult
	Tool       func(ctx context.Context, name string, args []string, limit time.Duration) ToolResult
	Volume     func(path string) (VolumeInfo, error)
	// DosDevice replaces DefineDosDeviceW (flags, name, raw target); nil is the real call.
	DosDevice   func(flags uint32, name, target string) error
	CreateLimit time.Duration
	QueryLimit  time.Duration
}

var _ Snapshots = VSS{}

func (v VSS) ps() func(context.Context, string, []string, time.Duration) ToolResult {
	if v.PowerShell != nil {
		return v.PowerShell
	}
	return RunPowerShell
}

func (v VSS) tool() func(context.Context, string, []string, time.Duration) ToolResult {
	if v.Tool != nil {
		return v.Tool
	}
	return RunSystemTool
}

func (v VSS) createLimit() time.Duration {
	if v.CreateLimit > 0 {
		return v.CreateLimit
	}
	return DefaultSnapCreateLimit
}

func (v VSS) queryLimit() time.Duration {
	if v.QueryLimit > 0 {
		return v.QueryLimit
	}
	return DefaultSnapQueryLimit
}

// VolumeOf finds the volume holding path.
func (v VSS) VolumeOf(path string) (VolumeInfo, error) {
	if v.Volume != nil {
		return v.Volume(path)
	}
	return VolumeOf(path)
}

// The scripts are constants: nothing from outside is ever placed into their text. The volume and the
// snapshot ID reach them only through the environment variables AAM_VSS_VOLUME and AAM_VSS_ID. Each script
// writes exactly one line "AAMJSON:{...}" as UTF-8 bytes straight to standard output.
const psPreamble = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
function Write-AamResult($o) {
  $j = ConvertTo-Json -InputObject $o -Compress -Depth 5
  $b = [Text.Encoding]::UTF8.GetBytes('AAMJSON:' + $j + "` + "`" + `n")
  $s = [Console]::OpenStandardOutput()
  $s.Write($b, 0, $b.Length)
  $s.Flush()
}
function Format-AamDate($d) {
  if ($null -eq $d) { return '' }
  return ([DateTime]$d).ToUniversalTime().ToString('o')
}
function Get-AamErr($e) {
  $x = $e.Exception
  $sc = -1
  try { if ($x.GetType().FullName -eq 'Microsoft.Management.Infrastructure.CimException') { $sc = [int64]$x.StatusCode } } catch { }
  return @{ text = [string]$x.Message; type = [string]$x.GetType().FullName; hresult = [int64]$x.HResult; status = [int64]$sc }
}
`

const psCreate = psPreamble + `$out = @{ rv = -1; id = ''; device = ''; volume = ''; created = ''; err = $null }
try {
  $vol = [string]$env:AAM_VSS_VOLUME
  if ($vol.Length -eq 0) { throw 'AAM_VSS_VOLUME is empty' }
  $r = Invoke-CimMethod -Namespace 'root/cimv2' -ClassName 'Win32_ShadowCopy' -MethodName 'Create' -Arguments @{ Volume = $vol; Context = 'ClientAccessible' }
  $out.rv = [int]$r.ReturnValue
  $out.id = [string]$r.ShadowID
} catch {
  $out.err = Get-AamErr $_
  Write-AamResult $out
  exit 0
}
if ($out.rv -eq 0 -and $out.id.Length -gt 0) {
  try {
    $s = @(Get-CimInstance -Namespace 'root/cimv2' -ClassName 'Win32_ShadowCopy' | Where-Object { $_.ID -eq $out.id })
    if ($s.Count -ge 1) {
      $out.device = [string]$s[0].DeviceObject
      $out.volume = [string]$s[0].VolumeName
      $out.created = Format-AamDate $s[0].InstallDate
    }
  } catch { $out.err = Get-AamErr $_ }
}
Write-AamResult $out
`

const psList = psPreamble + `try {
  $items = @(Get-CimInstance -Namespace 'root/cimv2' -ClassName 'Win32_ShadowCopy' | ForEach-Object {
    @{ id = [string]$_.ID; volume = [string]$_.VolumeName; device = [string]$_.DeviceObject; created = (Format-AamDate $_.InstallDate) }
  })
  Write-AamResult @{ items = $items; err = $null }
} catch {
  Write-AamResult @{ items = @(); err = (Get-AamErr $_) }
}
`

const psDelete = psPreamble + `$out = @{ found = $false; deleted = $false; err = $null }
try {
  $id = [string]$env:AAM_VSS_ID
  if ($id -notmatch '^\{[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}\}$') { throw 'AAM_VSS_ID is not a snapshot ID' }
  $s = @(Get-CimInstance -Namespace 'root/cimv2' -ClassName 'Win32_ShadowCopy' | Where-Object { $_.ID -eq $id })
  if ($s.Count -gt 0) {
    $out.found = $true
    foreach ($x in $s) { Remove-CimInstance -InputObject $x }
    $out.deleted = $true
  }
} catch { $out.err = Get-AamErr $_ }
Write-AamResult $out
`

const psStorage = psPreamble + `try {
  $names = @{}
  foreach ($v in @(Get-CimInstance -Namespace 'root/cimv2' -ClassName 'Win32_Volume')) { $names[[string]$v.DeviceID] = [string]$v.Name }
  $items = @(Get-CimInstance -Namespace 'root/cimv2' -ClassName 'Win32_ShadowStorage' | ForEach-Object {
    $vid = [string]$_.Volume.DeviceID
    $did = [string]$_.DiffVolume.DeviceID
    @{ volume = $vid; volumeName = [string]$names[$vid]; diffVolume = $did; diffVolumeName = [string]$names[$did]; used = [string]$_.UsedSpace; allocated = [string]$_.AllocatedSpace; max = [string]$_.MaxSpace }
  })
  Write-AamResult @{ items = $items; err = $null }
} catch {
  Write-AamResult @{ items = @(); err = (Get-AamErr $_) }
}
`

type psErr struct {
	Text    string `json:"text"`
	Type    string `json:"type"`
	HResult int64  `json:"hresult"`
	Status  int64  `json:"status"`
}

func (e *psErr) String() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("%s [%s hresult 0x%08X status %d]", strings.TrimSpace(e.Text), e.Type, uint32(e.HResult), e.Status)
}

type psCreateOut struct {
	RV      int    `json:"rv"`
	ID      string `json:"id"`
	Device  string `json:"device"`
	Volume  string `json:"volume"`
	Created string `json:"created"`
	Err     *psErr `json:"err"`
}

type psListItem struct {
	ID      string `json:"id"`
	Volume  string `json:"volume"`
	Device  string `json:"device"`
	Created string `json:"created"`
}

type psListOut struct {
	Items []psListItem `json:"items"`
	Err   *psErr       `json:"err"`
}

type psDeleteOut struct {
	Found   bool   `json:"found"`
	Deleted bool   `json:"deleted"`
	Err     *psErr `json:"err"`
}

type psStorageItem struct {
	Volume         string `json:"volume"`
	VolumeName     string `json:"volumeName"`
	DiffVolume     string `json:"diffVolume"`
	DiffVolumeName string `json:"diffVolumeName"`
	Used           string `json:"used"`
	Allocated      string `json:"allocated"`
	Max            string `json:"max"`
}

type psStorageOut struct {
	Items []psStorageItem `json:"items"`
	Err   *psErr          `json:"err"`
}

const psResultPrefix = "AAMJSON:"

// decodePSResult finds the single result line in stdout and decodes it strictly into v.
func decodePSResult(stdout string, v any) error {
	var line string
	n := 0
	for _, l := range strings.Split(stdout, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(l, psResultPrefix) {
			line = l[len(psResultPrefix):]
			n++
		}
	}
	if n != 1 {
		return fmt.Errorf("%w: %d result lines", ErrSnapOutput, n)
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(line)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: %v", ErrSnapOutput, err)
	}
	if dec.More() {
		return fmt.Errorf("%w: trailing data", ErrSnapOutput)
	}
	return nil
}

// HRESULTs and CIM status codes meaning VSS or WMI cannot be used by this caller.
var unavailableHResults = map[uint32]bool{
	0x80041014: true, // WBEM_E_INITIALIZATION_FAILURE ("Initialization failure", VSS disabled, B5)
	0x80041003: true, // WBEM_E_ACCESS_DENIED
	0x80070005: true, // E_ACCESSDENIED
	0x80041010: true, // WBEM_E_INVALID_CLASS
	0x8004100E: true, // WBEM_E_INVALID_NAMESPACE
}

var unavailableCIMStatus = map[int64]bool{2: true /* access denied */, 3: true /* invalid namespace */, 5: true /* invalid class */}

var unavailableTexts = []string{"initialization failure", "access denied", "access is denied", "invalid class", "invalid namespace"}

// classifyException maps an exception from the script to a create error.
func classifyException(e *psErr) error {
	if e == nil {
		return &ErrSnapOther{RV: -1, Text: "no return value and no exception"}
	}
	low := strings.ToLower(e.Text)
	// CimException.StatusCode carries either a small MI result or the WMI HRESULT itself: an unelevated
	// caller on Windows 11 got "Initialization failure" with status 0x80041014.
	unavailable := unavailableHResults[uint32(e.HResult)] || unavailableCIMStatus[e.Status] || unavailableHResults[uint32(e.Status)]
	for _, t := range unavailableTexts {
		if strings.Contains(low, t) {
			unavailable = true
		}
	}
	if unavailable {
		return &SnapError{Kind: ErrSnapUnavailable, RV: -1, Text: e.String()}
	}
	return &ErrSnapOther{RV: -1, Text: e.String()}
}

// classifyCreateRV maps a non-zero Create return value.
func classifyCreateRV(rv int) error {
	switch rv {
	case 1:
		return &SnapError{Kind: ErrSnapUnavailable, RV: rv, Text: createRVText(rv)}
	case 6:
		return &SnapError{Kind: ErrSnapNoSpace, RV: rv, Text: createRVText(rv)}
	case 9:
		return &SnapError{Kind: ErrSnapBusy, RV: rv, Text: createRVText(rv)}
	}
	return &ErrSnapOther{RV: rv, Text: createRVText(rv)}
}

// toolFailure turns a run that produced no usable output into an error. ok is false when the run is
// usable and its output should be parsed.
func toolFailure(ctx context.Context, res ToolResult, kindOnTimeout error) (error, bool) {
	if res.TimedOut {
		if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err, true
		}
		return &SnapError{Kind: kindOnTimeout, RV: -1, Text: "killed after the time limit"}, true
	}
	if err := ctx.Err(); err != nil {
		return err, true
	}
	if res.SpawnErr != nil {
		return &ErrSnapOther{RV: -1, Text: "start PowerShell: " + res.SpawnErr.Error()}, true
	}
	return nil, false
}

func outputText(res ToolResult) string {
	t := strings.TrimSpace(res.Stdout + " " + res.Stderr)
	if len(t) > 2000 {
		t = t[:2000] + "..."
	}
	return fmt.Sprintf("exit %d: %s", res.Exit, t)
}

func parseCIMTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

// CreateSnapshot makes one ClientAccessible snapshot of volume.
func (v VSS) CreateSnapshot(ctx context.Context, volume string) (Snapshot, error) {
	if !validSnapVolume(volume) {
		return Snapshot{}, &ErrSnapOther{RV: -1, Text: fmt.Sprintf("volume %q is not a volume GUID path or mount point", volume)}
	}
	res := v.ps()(ctx, psCreate, []string{"AAM_VSS_VOLUME=" + volume}, v.createLimit())
	return parseCreate(ctx, res)
}

// parseCreate classifies one create run. When a snapshot ID was returned it is always in the result,
// even with an error, so the caller can record and delete it.
func parseCreate(ctx context.Context, res ToolResult) (Snapshot, error) {
	if err, failed := toolFailure(ctx, res, ErrSnapTimeout); failed {
		return Snapshot{}, err
	}
	var out psCreateOut
	if err := decodePSResult(res.Stdout, &out); err != nil {
		return Snapshot{}, &SnapError{Kind: ErrSnapOutput, RV: -1, Text: err.Error() + "; " + outputText(res)}
	}
	if out.RV == -1 {
		return Snapshot{}, classifyException(out.Err)
	}
	if out.RV != 0 {
		return Snapshot{}, classifyCreateRV(out.RV)
	}
	id, err := NormalizeShadowID(out.ID)
	if err != nil {
		return Snapshot{}, &SnapError{Kind: ErrSnapOutput, RV: 0, Text: fmt.Sprintf("return value 0 with snapshot ID %q", out.ID)}
	}
	snap := Snapshot{ID: id}
	if out.Err != nil || !reDevicePath.MatchString(out.Device) {
		text := fmt.Sprintf("device %q", out.Device)
		if out.Err != nil {
			text += "; " + out.Err.String()
		}
		return snap, &SnapError{Kind: ErrSnapNoDevice, RV: 0, Text: text}
	}
	snap.DevicePath = out.Device
	snap.Volume = out.Volume
	created, err := parseCIMTime(out.Created)
	if err != nil {
		return snap, &SnapError{Kind: ErrSnapNoDevice, RV: 0, Text: fmt.Sprintf("install date %q: %v", out.Created, err)}
	}
	snap.CreatedAt = created
	return snap, nil
}

// ListSnapshots lists every snapshot on the machine.
func (v VSS) ListSnapshots(ctx context.Context) ([]SnapshotInfo, error) {
	res := v.ps()(ctx, psList, nil, v.queryLimit())
	return parseList(ctx, res)
}

func parseList(ctx context.Context, res ToolResult) ([]SnapshotInfo, error) {
	if err, failed := toolFailure(ctx, res, ErrSnapTimeout); failed {
		return nil, fmt.Errorf("%w: list: %w", ErrSnapQuery, err)
	}
	var out psListOut
	if err := decodePSResult(res.Stdout, &out); err != nil {
		return nil, fmt.Errorf("%w: list: %w; %s", ErrSnapQuery, err, outputText(res))
	}
	if out.Err != nil {
		return nil, fmt.Errorf("%w: list: %w", ErrSnapQuery, classifyException(out.Err))
	}
	items := make([]SnapshotInfo, 0, len(out.Items))
	for _, it := range out.Items {
		// R3-10: an entry that does not parse (for example another program's
		// shadow copy from an unusual provider) is skipped, not fatal. Only IDs
		// this program recorded are ever acted on, and nothing here touches
		// the skipped entry.
		id, err := NormalizeShadowID(it.ID)
		if err != nil {
			continue
		}
		// A bad install date keeps the entry (zero CreatedAt): the snapshot exists, and
		// existence checks must not report a live snapshot as gone.
		created, err := parseCIMTime(it.Created)
		if err != nil {
			created = time.Time{}
		}
		items = append(items, SnapshotInfo{ID: id, Volume: it.Volume, DevicePath: it.Device, CreatedAt: created})
	}
	return items, nil
}

// SnapshotExists reports whether id is listed by Windows.
func (v VSS) SnapshotExists(ctx context.Context, id string) (bool, error) {
	nid, err := NormalizeShadowID(id)
	if err != nil {
		return false, err
	}
	list, err := v.ListSnapshots(ctx)
	if err != nil {
		return false, err
	}
	return listed(list, nid), nil
}

func listed(list []SnapshotInfo, id string) bool {
	for _, s := range list {
		if strings.EqualFold(s.ID, id) {
			return true
		}
	}
	return false
}

// DeleteSnapshot deletes one snapshot by ID with CIM; if that fails, with
// "vssadmin delete shadows /shadow={id} /quiet". Success is decided by the CIM listing, never by
// vssadmin's exit code or text (it exits non-zero for an ID that is already gone).
func (v VSS) DeleteSnapshot(ctx context.Context, id string) error {
	nid, err := NormalizeShadowID(id)
	if err != nil {
		return err
	}
	res := v.ps()(ctx, psDelete, []string{"AAM_VSS_ID=" + nid}, v.queryLimit())
	var cimErr error
	if ferr, failed := toolFailure(ctx, res, ErrSnapTimeout); failed {
		cimErr = ferr
	} else {
		var out psDeleteOut
		switch derr := decodePSResult(res.Stdout, &out); {
		case derr != nil:
			cimErr = fmt.Errorf("%w; %s", derr, outputText(res))
		case out.Err != nil:
			cimErr = errors.New(out.Err.String())
		case !out.Found:
			return nil // not listed: nothing to delete
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if cimErr == nil {
		list, lerr := v.ListSnapshots(ctx)
		if lerr == nil && !listed(list, nid) {
			return nil
		}
		cimErr = fmt.Errorf("still listed after CIM delete (list error: %v)", lerr)
	}
	vres := v.tool()(ctx, "vssadmin", []string{"delete", "shadows", "/shadow=" + nid, "/quiet"}, v.queryLimit())
	list, lerr := v.ListSnapshots(ctx)
	if lerr != nil {
		return fmt.Errorf("%w: delete %s: CIM: %v; vssadmin %s; then list: %w", ErrSnapQuery, nid, cimErr, outputText(vres), lerr)
	}
	if listed(list, nid) {
		return fmt.Errorf("%w: delete %s: still listed; CIM: %v; vssadmin %s", ErrSnapQuery, nid, cimErr, outputText(vres))
	}
	return nil
}

// ShadowStorage reports shadow storage associations (all when volume is empty). Read-only (P105).
func (v VSS) ShadowStorage(ctx context.Context, volume string) ([]ShadowStorageInfo, error) {
	res := v.ps()(ctx, psStorage, nil, v.queryLimit())
	all, err := parseStorage(ctx, res)
	if err != nil || volume == "" {
		return all, err
	}
	var out []ShadowStorageInfo
	for _, s := range all {
		if SameVolume(s.Volume, volume) || SameVolume(s.VolumeName, volume) {
			out = append(out, s)
		}
	}
	return out, nil
}

func parseStorage(ctx context.Context, res ToolResult) ([]ShadowStorageInfo, error) {
	if err, failed := toolFailure(ctx, res, ErrSnapTimeout); failed {
		return nil, fmt.Errorf("%w: shadow storage: %w", ErrSnapQuery, err)
	}
	var out psStorageOut
	if err := decodePSResult(res.Stdout, &out); err != nil {
		return nil, fmt.Errorf("%w: shadow storage: %w; %s", ErrSnapQuery, err, outputText(res))
	}
	if out.Err != nil {
		return nil, fmt.Errorf("%w: shadow storage: %w", ErrSnapQuery, classifyException(out.Err))
	}
	items := make([]ShadowStorageInfo, 0, len(out.Items))
	for _, it := range out.Items {
		used, err1 := strconv.ParseUint(it.Used, 10, 64)
		alloc, err2 := strconv.ParseUint(it.Allocated, 10, 64)
		maxv, err3 := strconv.ParseUint(it.Max, 10, 64)
		if err := errors.Join(err1, err2, err3); err != nil {
			return nil, fmt.Errorf("%w: shadow storage sizes: %v", ErrSnapQuery, err)
		}
		items = append(items, ShadowStorageInfo{
			Volume: it.Volume, VolumeName: it.VolumeName, DiffVolume: it.DiffVolume, DiffVolumeName: it.DiffVolumeName,
			Used: used, Allocated: alloc, Max: maxv, MaxUnbounded: maxv == ^uint64(0),
		})
	}
	return items, nil
}
