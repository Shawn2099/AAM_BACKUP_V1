//go:build sim

// Package scenario reads and checks a lane file of the real-life harness (HARNESS.md section 6).
// One TOML file per lane; new lanes need no code. Parsing is strict: unknown keys are errors.
package scenario

// Scenario is one lane file.
type Scenario struct {
	Lane         Lane          `toml:"lane"`
	Machine      Machine       `toml:"machine"`
	Program      Program       `toml:"program"`
	Data         Data          `toml:"data"`
	Staff        Staff         `toml:"staff"`
	Events       []Event       `toml:"events"`
	Operator     Operator      `toml:"operator"`
	Expectations []Expectation `toml:"expectations"`
	Lab          Lab           `toml:"lab"`
}

// Lane names the lane and its time.
type Lane struct {
	Name  string `toml:"name"`
	Seed  int64  `toml:"seed"`
	Start string `toml:"start"` // lab date of day 1, "2026-12-07" (Indian time)
	Days  int    `toml:"days"`
	Time  string `toml:"time"` // "lapse" or "real"
}

// Machine is the server the program runs on.
type Machine struct {
	Cores           int    `toml:"cores"`             // 0 = all
	MemoryCapMB     int    `toml:"memory_cap_mb"`     // 0 = none
	SourceDrive     string `toml:"source_drive"`      // "E:"
	SourceFolder    string `toml:"source_folder"`     // "aam_lab\\source"
	DataVolumeGB    int    `toml:"data_volume_gb"`    // 0 = the system drive
	ShadowStorageGB int    `toml:"shadow_storage_gb"` // 0 = unchanged
	BWLimitNAS      string `toml:"bwlimit_nas"`       // rclone --bwlimit value, "" = none
	BWLimitCloud    string `toml:"bwlimit_cloud"`
}

// Program is the product's settings for the lane.
type Program struct {
	Mode          string     `toml:"mode"` // "year" or "whole"
	Schedules     []Schedule `toml:"schedules"`
	Window        Window     `toml:"window"`
	BudgetsMin    Budgets    `toml:"budgets_min"`
	RetentionDays int        `toml:"retention_days"`
	CheckDays     []string   `toml:"check_days"` // weekday names for the weekly check
	Wake          bool       `toml:"wake"`
	Shutdown      bool       `toml:"shutdown"`
}

// Schedule is one nightly start.
type Schedule struct {
	Target string `toml:"target"` // "nas" or "cloud"
	At     string `toml:"at"`     // "HH:MM"
}

// Window is the night window.
type Window struct {
	Start string `toml:"start"`
	End   string `toml:"end"`
}

// Budgets are run-time budgets in minutes per target.
type Budgets struct {
	NAS   int `toml:"nas"`
	Cloud int `toml:"cloud"`
}

// Data is the starting tree.
type Data struct {
	Size  string   `toml:"size"`  // "demo", "small", "office", "full" or "custom"
	Scale float64  `toml:"scale"` // multiplies the file counts of the size; 0 = 1
	Years []string `toml:"years"` // year folders at the start, oldest first
	// Start tree: either a total spread over the year folders, or a count per year folder.
	// Each overrides the size's default; when one is set the other is not used.
	FilesTotal   int `toml:"files_total"`
	FilesPerYear int `toml:"files_per_year"`
	// File sizes, for the seed and for files staff add later: uniform between the two ("1MB", "5MB").
	MinFileSize   string   `toml:"min_file_size"`
	MaxFileSize   string   `toml:"max_file_size"`
	ChangedPerDay string   `toml:"changed_per_day"` // informational for the staff model
	ClientsPerYr  int      `toml:"clients_per_year"`
	Mix           []Share  `toml:"mix"`         // file type mix
	LargeDaily    []Large  `toml:"large_daily"` // large files that change every day
	NameStyles    []string `toml:"name_styles"` // "malayalam", "long", "special", "case"
	Tally         bool     `toml:"tally"`       // a Tally data folder in the current year
}

// Share is one weighted entry of a mix.
type Share struct {
	Kind   string  `toml:"kind"`
	Weight float64 `toml:"weight"`
}

// Large is one large daily-changing file (mail store style).
type Large struct {
	Name          string `toml:"name"` // path inside the current year folder
	Size          string `toml:"size"`
	ChangePerDay  string `toml:"change_per_day"`
	AppendPerDay  string `toml:"append_per_day"`
	ChangeAtHHMM  string `toml:"change_at"` // "" = a random working hour
	LeaveOpenOver bool   `toml:"leave_open_overnight"`
}

// Staff is the people model.
type Staff struct {
	Count               int      `toml:"count"`
	Hours               Window   `toml:"hours"` // working day, default 09:30-18:30
	Lunch               Window   `toml:"lunch"` // default 13:00-14:00
	WorkDays            []string `toml:"work_days"`
	Holidays            []string `toml:"holidays"` // dates
	ActionsPerHour      float64  `toml:"actions_per_hour"`
	Mix                 []Share  `toml:"mix"`
	OpenOvernightShare  float64  `toml:"open_overnight_share"`  // share of opened documents left open at night
	TallyOvernightShare float64  `toml:"tally_overnight_share"` // share of days Tally is left open at midnight
	TallyLock           string   `toml:"tally_lock"`            // "exclusive" or "range"
	LateNights          []string `toml:"late_nights"`           // dates, or "deadlines"
	LateUntil           string   `toml:"late_until"`            // "01:00"
	LateStaff           int      `toml:"late_staff"`
}

// Event is one dated happening for an actor.
type Event struct {
	Day    int            `toml:"day"`  // one day, or
	Days   string         `toml:"days"` // a range "4..7"
	At     string         `toml:"at"`   // "HH:MM", lab time on that day
	Actor  string         `toml:"actor"`
	Event  string         `toml:"event"`
	Params map[string]any `toml:"params"`
	// Deliberate marks an event whose start or end is meant to lie close to a program timer (an update restart
	// one minute into the window, a server that comes on two minutes before the 06:00 stop). The timer lint
	// (TimerClashes) does not report it. The scenario's expectations must not depend on which comes first.
	Deliberate bool `toml:"deliberate"`
}

// Operator is the person at the dashboard.
type Operator struct {
	ReactionDelay string           `toml:"reaction_delay"` // Go duration or "next_working_morning"
	Actions       []OperatorAction `toml:"actions"`
}

// OperatorAction is one dated operator action.
type OperatorAction struct {
	Day    int            `toml:"day"`
	At     string         `toml:"at"`
	Action string         `toml:"action"`
	Params map[string]any `toml:"params"`
}

// Expectation is what must be seen on given days. Anything not listed must be a normal night.
type Expectation struct {
	Day      int               `toml:"day"`
	Days     string            `toml:"days"`
	Statuses map[string]string `toml:"statuses"` // target -> status
	Mails    []string          `toml:"mails"`    // expected critical mail kinds
	Years    map[string]string `toml:"years"`    // "FY27-28/source" -> "folder", "FY26-27/nas" -> "retired" (timeline.CompareYears)
	Note     string            `toml:"note"`
}
