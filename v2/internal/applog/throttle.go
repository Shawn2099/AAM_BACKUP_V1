package applog

import (
	"sync"
	"time"
)

// ThrottleEvery is how often a failure that keeps repeating is logged again.
const ThrottleEvery = time.Hour

// Throttle keeps a per-minute error from filling the log (F25). The first failure of a key is logged, then at
// most one line per ThrottleEvery with the number of repeats since the last line. OK reports that the key
// worked again, once, so the caller can log "works again". The zero value is ready to use.
type Throttle struct {
	mu   sync.Mutex
	keys map[string]*throttleState
}

type throttleState struct {
	lastLogged time.Time
	lastErr    string
	repeats    int
}

// Failed records one failure of key with error text msg. It returns whether to log now and how many failures
// were swallowed since the last logged line. A changed error text is logged at once.
func (t *Throttle) Failed(key, msg string, now time.Time) (logNow bool, repeats int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.keys == nil {
		t.keys = map[string]*throttleState{}
	}
	st := t.keys[key]
	if st == nil {
		t.keys[key] = &throttleState{lastLogged: now, lastErr: msg}
		return true, 0
	}
	if st.lastErr != msg || now.Sub(st.lastLogged) >= ThrottleEvery || now.Before(st.lastLogged) {
		n := st.repeats
		st.lastLogged, st.lastErr, st.repeats = now, msg, 0
		return true, n
	}
	st.repeats++
	return false, 0
}

// OK records that key worked. It returns true when the key had been failing, so "works again" is logged once.
func (t *Throttle) OK(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, failing := t.keys[key]; !failing {
		return false
	}
	delete(t.keys, key)
	return true
}
