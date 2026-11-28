package fy

import (
	"errors"
	"fmt"
	"time"
)

// Sentinel errors of the fy package (05 s3). ErrBadName is declared in fy.go.
var (
	ErrBadMonthDay   = errors.New("fy: invalid month-day")
	ErrBadDate       = errors.New("fy: invalid date")
	ErrBadMode       = errors.New("fy: invalid mode")
	ErrNotPreviousFY = errors.New("fy: not the previous financial year")
)

// Source modes (03 config key source.mode).
const (
	ModeFY         = "fy"
	ModeWholeDrive = "whole_drive"
)

// Pass order values (03 s3.2 pass_order): current first (F11), then previous, then next.
const (
	PassOrderCurrent  = 0
	PassOrderPrevious = 1
	PassOrderNext     = 2
)

// State is the state of the previous FY for one target.
type State string

// Previous-FY states (05 s5).
const (
	StateActive  State = "active"
	StateHeld    State = "held"
	StateRetired State = "retired"
)

// Pass is one expected pass of a backup or audit occurrence. FY is "" for whole_drive.
type Pass struct {
	FY    string
	Order int
}

// Config is the pass-relevant subset of the fy settings.
type Config struct {
	Mode              string
	OverlapActivateOn MonthDay
	OldYearDeadline   MonthDay
}

// Effective is the previous-FY state for one target. The state-machine fields of 05 s3 (active
// since, deadline, retired at, source, init, problems) are added with the state machine.
type Effective struct {
	FY    FY
	State State
}

// ExpectedPasses returns the pass set of an occurrence at now, in order 0,1,2 (05 s6.2).
// On error it returns nil.
func ExpectedPasses(cfg Config, now time.Time, prev Effective) ([]Pass, error) {
	switch cfg.Mode {
	case ModeWholeDrive:
		return []Pass{{FY: "", Order: PassOrderCurrent}}, nil
	case ModeFY:
	default:
		return nil, fmt.Errorf("%w: %q", ErrBadMode, cfg.Mode)
	}

	ov := cfg.OverlapActivateOn
	if !ov.valid() || (ov.Month >= time.April && ov.Month <= time.September) {
		return nil, fmt.Errorf("%w: overlap %02d-%02d", ErrBadMonthDay, int(ov.Month), ov.Day)
	}

	cur := Of(now)
	passes := []Pass{{FY: cur.Name(), Order: PassOrderCurrent}}

	if prev.FY != cur.Prev() {
		return nil, fmt.Errorf("%w: got %s, want %s", ErrNotPreviousFY, prev.FY.Name(), cur.Prev().Name())
	}
	if prev.State == StateActive {
		passes = append(passes, Pass{FY: cur.Prev().Name(), Order: PassOrderPrevious})
	}

	if !now.Before(ActivationTime(cur, ov)) {
		passes = append(passes, Pass{FY: cur.Next().Name(), Order: PassOrderNext})
	}
	return passes, nil
}
