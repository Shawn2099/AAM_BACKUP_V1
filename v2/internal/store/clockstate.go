package store

import (
	"context"

	"aam/internal/core/schedule"
)

// ClockState reads settings clock_state (written by core/clockwatch): the saved last known good time and the
// clock episode. A missing value is the zero state. A value that cannot be read or parsed returns an error; the
// readers (notify, the watchdog) then behave as if they did not know the state (PB1, PB2).
func (d *DB) ClockState(ctx context.Context) (schedule.ClockState, error) {
	raw, ok, err := d.GetSetting(ctx, KeyClockState)
	if err != nil || !ok {
		return schedule.ClockState{}, err
	}
	return schedule.ParseClockState(raw)
}
