package cli

import "context"

// DoctorCheck mirrors 19 s3 Check (Name, Result, Detail). STUB.
type DoctorCheck struct {
	Name   string
	Result string
	Detail string
}

// DoctorOps is the seam used by `doctor` (19 s3: doctor.Run). STUB.
type DoctorOps interface {
	Run(ctx context.Context, quick bool) []DoctorCheck
}

// STUB (M2-C23 test seam for CLI-037; the real verb file is cmd_doctor.go of M2-C24).
func cmdDoctor(env Env, args []string) int {
	panic("not implemented")
}
