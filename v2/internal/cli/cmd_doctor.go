package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
)

// DoctorCheck is one row as the CLI prints it (19 s3 Check): Name is the check id, Result the state
// (PASS, WARN, FAIL, SKIPPED, INFO) and Detail the one-line message.
type DoctorCheck struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Detail string `json:"detail"`
}

// DoctorOps is the seam used by `doctor` (19 s3: doctor.Run). The live implementation is in doctor_live.go.
type DoctorOps interface {
	Run(ctx context.Context, quick bool) []DoctorCheck
}

// doctorUsage is the usage text of `aam doctor` (22 s6.1).
const doctorUsage = "Usage: aam doctor [--json] [--quick]"

// cmdDoctor implements `aam doctor [--json] [--quick]` (22 s5, s6.1). Elevation is checked by Run before this.
// It prints one line per check ("STATE  id  detail", the doctor.FormatLine shape) or a JSON array, and exits 1
// when any check is FAIL, else 0. WARN and SKIPPED do not fail the command.
func cmdDoctor(env Env, args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "print the checks as a JSON array")
	quick := fs.Bool("quick", false, "run the quick checks only")
	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(env.Stdout, doctorUsage)
			return ExitOK
		}
		fmt.Fprintf(env.Stderr, "%v\n%s\n", err, doctorUsage)
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(env.Stderr, "unexpected argument %q\n%s\n", fs.Arg(0), doctorUsage)
		return ExitUsage
	}
	if env.Doctor == nil {
		fmt.Fprintln(env.Stderr, "doctor is not wired in this build")
		return ExitFail
	}

	checks := env.Doctor.Run(context.Background(), *quick)
	if *asJSON {
		if checks == nil {
			checks = []DoctorCheck{}
		}
		if err := json.NewEncoder(env.Stdout).Encode(checks); err != nil {
			fmt.Fprintf(env.Stderr, "cannot write JSON: %v\n", err)
			return ExitFail
		}
	} else {
		for _, c := range checks {
			fmt.Fprintf(env.Stdout, "%s  %s  %s\n", c.Result, c.Name, c.Detail)
		}
	}
	for _, c := range checks {
		if c.Result == "FAIL" {
			return ExitFail
		}
	}
	return ExitOK
}
