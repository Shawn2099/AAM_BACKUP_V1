//go:build windows

package winsys

import (
	"testing"

	"golang.org/x/sys/windows/svc"
)

// SCM recovery fix: a Stopped status sent by the handler must not reach x/sys, which would report
// SERVICE_STOPPED with exit code 0 (svc.Status has no exit code) before Execute returns. The final
// Stopped status is reported by x/sys with the (svcSpecific, code) Execute returns.
func TestSvcHandlerDropsStoppedStatusAndKeepsExitCode(t *testing.T) {
	h := &svcHandler{fn: func(_ []string, _ <-chan ChangeRequest, s chan<- Status) (bool, uint32) {
		s <- Status{State: StateStartPending, CheckPoint: 1, WaitHint: 30000}
		s <- Status{State: StateRunning, Accepts: AcceptStop | AcceptShutdown}
		s <- Status{State: StateStopPending, CheckPoint: 1, WaitHint: 5000}
		s <- Status{State: StateStopped, ExitCode: 9, ServiceSpecific: true}
		return true, 9
	}}

	r := make(chan svc.ChangeRequest)
	changes := make(chan svc.Status, 16)
	ss, code := h.Execute(nil, r, changes)
	close(r)
	close(changes)

	if !ss || code != 9 {
		t.Fatalf("Execute returned (%v, %d), want (true, 9)", ss, code)
	}
	var got []svc.State
	for c := range changes {
		if c.State == svc.Stopped {
			t.Fatalf("a Stopped status reached x/sys changes: %+v", c)
		}
		got = append(got, c.State)
	}
	want := []svc.State{svc.StartPending, svc.Running, svc.StopPending}
	if len(got) != len(want) {
		t.Fatalf("forwarded states %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("forwarded states %v, want %v", got, want)
		}
	}
}
