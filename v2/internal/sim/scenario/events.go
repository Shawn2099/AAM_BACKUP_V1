//go:build sim

package scenario

import (
	"fmt"
	"sort"
	"strings"
)

// Lab is the [lab] group: where and how the lane's stand-ins are made on the machine (H3).
type Lab struct {
	Index       int     `toml:"index"`            // 0..99; ports and the NAS address follow from it; -1 or absent: from the lane name
	NAS         string  `toml:"nas"`              // "stand_in" (default) or "remote" (a real other machine, P146)
	NASMAC      string  `toml:"nas_mac"`          // the stand-in's MAC for the magic packet, default 02:aa:51:00:00:<index+10>
	NASBootS    float64 `toml:"nas_boot_s"`       // seconds from a valid wake packet to the share being reachable, default 40
	NASVolumeMB int     `toml:"nas_volume_mb"`    // > 0: the NAS share is on a lab virtual disk of this size
	SourceVolMB int     `toml:"source_volume_mb"` // > 0: the source is on a lab virtual disk of this size
	JudgeAt     string  `toml:"judge_at"`         // lab time of the morning judgment, default "07:30"
	// NASPath and NASUser are for nas = "remote" only: the lane's own folder on the real NAS share
	// (\\host\share\aam_sim_<lane>; the product's nas.path is its "main" subfolder) and the share login. The
	// password is never in a scenario: aamsim takes it from AAM_INT_NAS_PASSWORD (labfile.RemoteNASPasswordEnv).
	NASPath       string `toml:"nas_path"`
	NASUser       string `toml:"nas_user"`
	ReactionDelay string `toml:"-"`
}

// Param types.
const (
	pInt, pFloat, pString, pBool = "int", "float", "string", "bool"
)

// Kinds of events.
const (
	KindPoint = "point" // happens once on each day of its range, at its time
	KindState = "state" // holds from its time until the end of its last day, or for params.hours
)

// EventSpec describes one actor event.
type EventSpec struct {
	Kind   string
	Params map[string]string
	// NeedsProduct: the event acts on the installed lab product (service, settings, binaries) and is
	// reported "needs the product" in a dry run.
	NeedsProduct bool
	// NotAvailable: no mechanism yet; the controller reports it and does nothing.
	NotAvailable string
	Help         string
}

var hours = map[string]string{"hours": pFloat}

// keyRemovedNA: the product keeps the bucket key in its secrets store (set-secret gcs_key_json) and never
// reads the harness's key file, and it has no way to remove a stored secret (set-secret refuses an empty
// key). Moving the harness's file away would change nothing the product sees, so the event is not done.
const keyRemovedNA = "the product has no way to remove a stored bucket key (set-secret refuses an empty key)"

func with(m map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

// trigger parameters: act when a trace record appears (SIMULATION.md section 3.3), optionally later.
var trigger = map[string]string{"after_step": pString, "edge": pString, "target": pString, "delay_s": pFloat}

// Catalogue is every event of every actor other than the office (whose events are in officeParams).
var Catalogue = map[string]map[string]EventSpec{
	"server": {
		"power_cut":            {Kind: KindPoint, Params: trigger, NeedsProduct: true, Help: "kill the lab service's process tree at once"},
		"off":                  {Kind: KindState, Params: hours, NeedsProduct: true, Help: "lab service stopped and watchdog task disabled"},
		"on":                   {Kind: KindPoint, NeedsProduct: true, Help: "watchdog task enabled, lab service started"},
		"update_restart":       {Kind: KindPoint, Params: map[string]string{"pause_min": pFloat}, NeedsProduct: true, Help: "service stop, pause, start"},
		"service_stop":         {Kind: KindPoint, NeedsProduct: true},
		"service_start":        {Kind: KindPoint, NeedsProduct: true},
		"crash":                {Kind: KindPoint, NeedsProduct: true, Help: "kill the service process only"},
		"crash_loop":           {Kind: KindPoint, NeedsProduct: true, NotAvailable: "needs a lab crash build of the product (H2)"},
		"hang":                 {Kind: KindState, Params: with(hours, "minutes", pFloat), NeedsProduct: true, Help: "suspend the service process"},
		"cpu_limit":            {Kind: KindState, Params: with(hours, "cores", pInt), NeedsProduct: true},
		"memory_limit":         {Kind: KindState, Params: with(hours, "mb", pInt), NeedsProduct: true},
		"limits_off":           {Kind: KindPoint, NeedsProduct: true},
		"busy_disk":            {Kind: KindState, Params: with(hours, "minutes", pFloat, "mb", pInt)},
		"source_full":          {Kind: KindState, Params: with(hours, "free_mb", pInt), Help: "needs [lab] source_volume_mb"},
		"data_disk_low":        {Kind: KindState, Params: with(hours, "free_mb", pInt), NotAvailable: "needs a lab data volume (program data on a virtual disk, H2 install)"},
		"shadow_storage_small": {Kind: KindState, Params: with(hours, "mb", pInt), Help: "needs [lab] source_volume_mb"},
		"vss_disabled":         {Kind: KindState, Params: hours},
		"competing_snapshot":   {Kind: KindPoint, Params: trigger},
		"snapshot_lost":        {Kind: KindState, Params: with(trigger, "mb", pInt, "hours", pFloat), Help: "overwrite churn on the lab source volume during the run"},
		"foreign_snapshot":     {Kind: KindPoint},
		"internet_down":        {Kind: KindState, Params: hours, Help: "firewall rules for the lab programs; the local time server, mail server and bucket stand-in go down too"},
		"internet_up":          {Kind: KindPoint},
		"slow_line":            {Kind: KindState, Params: map[string]string{"bwlimit": pString}, NeedsProduct: true, NotAvailable: "bandwidth limit is a program setting (no lab key)"},
		"antivirus":            {Kind: KindState, Params: hours, Help: "rclone.exe of the lane moved away and restored"},
		"rclone_restore":       {Kind: KindPoint},
		"upgrade":              {Kind: KindPoint, NeedsProduct: true, NotAvailable: "needs the lab installer (H2)"},
		"source_switched":      {Kind: KindPoint, NeedsProduct: true, NotAvailable: "operator settings change (no settings driver yet)"},
	},
	"nas": {
		"off":                 {Kind: KindPoint},
		"on":                  {Kind: KindPoint},
		"already_on":          {Kind: KindPoint, Help: "switch the NAS on before the night"},
		"no_wake":             {Kind: KindState, Params: hours, Help: "wake packets ignored"},
		"wake_late":           {Kind: KindState, Params: with(hours, "boot_s", pFloat)},
		"drop":                {Kind: KindPoint, Params: trigger, Help: "NAS powers off mid-run"},
		"refuse_shutdown":     {Kind: KindState, Params: with(hours, "exit", pInt), Help: "the stand-in exits with the refusal code (default 5)"},
		"stay_on":             {Kind: KindState, Params: hours, Help: "shutdown accepted but the NAS stays on"},
		"password_change":     {Kind: KindPoint},
		"login_clash":         {Kind: KindState, Params: hours, Help: "a SYSTEM connection to the NAS under the other lab user (1219)"},
		"disk_fill":           {Kind: KindState, Params: with(hours, "percent", pInt, "mb", pInt)},
		"versions_unwritable": {Kind: KindState, Params: hours},
		"share_missing":       {Kind: KindState, Params: hours},
		"file_open":           {Kind: KindState, Params: with(hours, "path", pString)},
		"always_on":           {Kind: KindPoint, Help: "NAS stays on; the program's wake and shutdown settings decide the rest"},
		"damage":              {Kind: KindPoint, Params: map[string]string{"count": pInt}, Help: "lab.nas = remote only: same-size damage to files in the lane's NAS main (bytes changed, size and time kept), for the weekly check to find (L18)"},
		"unreachable":         {Kind: KindState, Params: hours, Help: "lab.nas = remote only: the NAS is off or cut from the network for the lab program (an outbound block of TCP 445/139 for the lane's aam.exe and rclone.exe; the real install and the harness still reach the share)"},
	},
	"cloud": {
		"unreachable":     {Kind: KindState, Params: hours},
		"reachable":       {Kind: KindPoint},
		"read_only":       {Kind: KindState, Params: hours},
		"slow":            {Kind: KindState, Params: hours, NotAvailable: "a folder stand-in cannot be slow without a filter driver"},
		"key_removed":     {Kind: KindState, Params: hours, NotAvailable: keyRemovedNA},
		"key_restored":    {Kind: KindPoint, NotAvailable: keyRemovedNA},
		"object_changed":  {Kind: KindPoint, Params: map[string]string{"count": pInt, "path": pString, "year": pString}},
		"object_deleted":  {Kind: KindPoint, Params: map[string]string{"count": pInt, "path": pString}},
		"marker_removed":  {Kind: KindPoint},
		"marker_replaced": {Kind: KindPoint},
	},
	"mail": {
		"down":          {Kind: KindState, Params: hours},
		"up":            {Kind: KindPoint},
		"login_refused": {Kind: KindState, Params: hours},
		"slow":          {Kind: KindState, Params: with(hours, "seconds", pFloat)},
		"rcpt_refused":  {Kind: KindState, Params: with(hours, "rcpt", pString)},
		"bad_cert":      {Kind: KindState, Params: hours},
		"drop_mid":      {Kind: KindState, Params: hours},
	},
	"clock": {
		"ok":    {Kind: KindPoint},
		"fix":   {Kind: KindPoint},
		"jump":  {Kind: KindPoint, Params: map[string]string{"by": pString}},
		"back":  {Kind: KindPoint, Params: map[string]string{"by": pString}},
		"drift": {Kind: KindPoint, Params: map[string]string{"per_day": pString}},
		"cmos":  {Kind: KindPoint, Params: map[string]string{"date": pString}},
	},
	"nettime": {
		"ok":       {Kind: KindPoint},
		"down":     {Kind: KindState, Params: hours},
		"wrong":    {Kind: KindState, Params: with(hours, "by", pString)},
		"slow":     {Kind: KindState, Params: with(hours, "seconds", pFloat)},
		"no_date":  {Kind: KindState, Params: hours},
		"bad_cert": {Kind: KindState, Params: hours},
	},
}

// OperatorSpec describes an operator action and how the operator actor carries it out.
type OperatorSpec struct {
	Via    string // "dashboard", "cli" or "" (not available yet)
	Params map[string]string
	Note   string
}

// Operators is every operator action.
var Operators = map[string]OperatorSpec{
	"login":               {Via: "dashboard"},
	"status":              {Via: "dashboard", Note: "GET /status; also `aam status`"},
	"run_now":             {Via: "dashboard", Params: map[string]string{"target": pString}, Note: "POST /trigger/backup"},
	"verify_now":          {Via: "dashboard", Params: map[string]string{"target": pString}, Note: "POST /trigger/weekly_audit"},
	"more_days":           {Via: "cli", Params: map[string]string{"target": pString, "fy": pString}, Note: "aam decide extend_final"},
	"accept_retire":       {Via: "cli", Params: map[string]string{"target": pString, "fy": pString}, Note: "aam decide retire_folder"},
	"accept_destination":  {Via: "cli", Params: map[string]string{"target": pString}, Note: "aam decide adopt_target"},
	"accept_volume":       {Note: "no page or verb for accepting a source volume yet"},
	"set_schedule":        {Via: "dashboard", Params: map[string]string{"target": pString, "schedule": pString}, Note: "Settings page: <target>.schedule (\"daily HH:MM\", \"manual\", \"off\"); the whole form is posted back"},
	"set_budget":          {Via: "dashboard", Params: map[string]string{"target": pString, "hours": pInt}, Note: "Settings page: <target>.max_hours"},
	"set_setting":         {Via: "dashboard", Params: map[string]string{"key": pString, "value": pString}, Note: "Settings page: any field by its key (a box takes on or off)"},
	"switch_source":       {Params: map[string]string{"path": pString}, Note: "settings form not driven yet"},
	"change_nas_password": {Note: "the password must also change on the NAS stand-in; settings form not driven yet"},
	"add_login":           {Note: "no verb for adding a dashboard login yet"},
	"doctor":              {Via: "cli", Note: "aam doctor"},
	"cli_status":          {Via: "cli", Note: "aam status"},
}

// Spec returns the spec of an actor event.
func Spec(actor, event string) (EventSpec, bool) {
	if actor == "office" {
		p, ok := officeParams[event]
		return EventSpec{Kind: KindPoint, Params: p}, ok
	}
	s, ok := Catalogue[actor][event]
	return s, ok
}

func actorEvents(actor string) []string {
	var out []string
	if actor == "office" {
		for k := range officeParams {
			out = append(out, k)
		}
	} else {
		for k := range Catalogue[actor] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func allActors() []string {
	out := []string{"office"}
	for k := range Catalogue {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Forbidden events are refused by validation: the harness never restarts or shuts down a machine.
var Forbidden = map[string]string{
	"server reboot":   "the harness never restarts a machine (P143); use update_restart (service stop, pause, start)",
	"server shutdown": "the harness never shuts down a machine (P143); use off (service stopped)",
}

// validateEvents checks the events and operator actions against the catalogue.
func (s *Scenario) validateEvents(add func(string, ...any)) {
	for i, e := range s.Events {
		where := fmt.Sprintf("events[%d] (%s %s)", i, e.Actor, e.Event)
		if _, _, err := s.EventDays(e.Day, e.Days); err != nil {
			add("%s: %v", where, err)
		}
		if e.At != "" && !hhmmRe.MatchString(e.At) {
			add(`%s: at must be "HH:MM", got %q`, where, e.At)
		}
		if why, bad := Forbidden[e.Actor+" "+e.Event]; bad {
			add("%s: not allowed: %s", where, why)
			continue
		}
		known := false
		for _, a := range allActors() {
			known = known || a == e.Actor
		}
		if !known {
			add("%s: unknown actor %q (%s)", where, e.Actor, strings.Join(allActors(), ", "))
			continue
		}
		sp, ok := Spec(e.Actor, e.Event)
		if !ok {
			add("%s: unknown event for %s (%s)", where, e.Actor, strings.Join(actorEvents(e.Actor), ", "))
			continue
		}
		for _, p := range checkParams(sp.Params, e.Params) {
			add("%s: %s", where, p)
		}
		if e.Actor == "office" {
			if l, ok := e.Params["lock"].(string); ok && l != "exclusive" && l != "range" && l != "share_read" {
				add(`%s: lock must be "exclusive", "range" or "share_read", got %q`, where, l)
			}
		}
		if st, ok := e.Params["after_step"].(string); ok && !validStep(st) {
			add("%s: after_step %q is not a trace step (S0..S10, S7a..S7f, W1..W4)", where, st)
		}
		if ed, ok := e.Params["edge"].(string); ok && ed != "start" && ed != "end" {
			add(`%s: edge must be "start" or "end"`, where)
		}
		for _, k := range []string{"by", "per_day"} {
			if v, ok := e.Params[k].(string); ok {
				if _, err := ParseSpan(v); err != nil {
					add("%s: %s: %v", where, k, err)
				}
			}
		}
		if v, ok := e.Params["date"].(string); ok {
			if _, err := parseDate(v); err != nil {
				add("%s: date: %v", where, err)
			}
		}
	}
	for i, a := range s.Operator.Actions {
		sp, ok := Operators[a.Action]
		if !ok {
			add("operator.actions[%d]: unknown action %q (%s)", i, a.Action, strings.Join(sortedKeys(Operators), ", "))
			continue
		}
		for _, p := range checkParams(sp.Params, a.Params) {
			add("operator.actions[%d]: %s", i, p)
		}
	}
}

func validStep(s string) bool {
	for _, x := range []string{"S0", "S1", "S2", "S3", "S4", "S5", "S6", "S7", "S7a", "S7b", "S7c", "S7d", "S7e", "S7f", "S8", "S9", "S10", "W1", "W2", "W3", "W4"} {
		if s == x {
			return true
		}
	}
	return false
}
