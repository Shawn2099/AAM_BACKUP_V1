package runner

import (
	"errors"
	"strings"
	"testing"

	"aam/internal/core/faults"
	"aam/internal/rclone"
)

// scanRcloneLog feeds rclone --use-json-log lines through the product's own scanner, as Tool.Run does for every
// step that names a --log-file (probe_object included), so the table below classifies what the runner really sees.
func scanRcloneLog(lines ...string) rclone.Summary {
	sc := rclone.NewScanner(nil)
	for _, l := range lines {
		sc.Feed(rclone.ParseLine([]byte(l)))
	}
	s, _ := sc.Finish()
	return s
}

// threeAttempts is the shape rclone writes with --retries 3: each attempt's error line, then its marker.
func threeAttempts(errLine, msg string) []string {
	var out []string
	for i := 1; i <= 3; i++ {
		out = append(out, errLine,
			`{"level":"error","msg":"Attempt `+string(rune('0'+i))+`/3 failed with 1 errors and: `+msg+`","source":"cmd/cmd.go:283"}`)
	}
	return out
}

// TestTestWriteFailureClassification pins how a failed bucket/NAS test write (pipeline_pass.go testWrite ->
// measureFailure with own code AAM-DST-12) is named. A line that is down (DNS, connect, firewall, timeout) is
// AAM-CLD-01 "Cannot reach Google Cloud", retryable; a reachable bucket that refuses the write keeps its own code;
// only an unrecognised failure is the generic AAM-DST-12. The first row is the L20b lab day 13 evidence: the bucket
// stand-in is a local folder, so its "unreachable" ACL gives a local file-system error that a real bucket never
// prints, and AAM-DST-12 is the correct name for it.
func TestTestWriteFailureClassification(t *testing.T) {
	const fsErr = "The system cannot find the file specified."
	dnsMsg := `Post "https://storage.googleapis.com/upload/storage/v1/b/aam-bkt/o?alt=json&name=.aam_write_test_x&uploadType=multipart": dial tcp: lookup storage.googleapis.com: no such host`
	fwMsg := `Post "https://storage.googleapis.com/upload/storage/v1/b/aam-bkt/o": dial tcp 142.250.183.27:443: connectex: An attempt was made to access a socket in a way forbidden by its access permissions.`
	toMsg := `Post "https://oauth2.googleapis.com/token": dial tcp 142.250.183.10:443: i/o timeout`
	denyMsg := `googleapi: Error 403: aam-sa@p.iam.gserviceaccount.com does not have storage.objects.create access to the Google Cloud Storage object., forbidden`
	errLine := func(msg string) string {
		return `{"level":"error","msg":"Failed to copy: ` + strings.ReplaceAll(msg, `"`, `\"`) + `","object":"test_write.txt","objectType":"*local.Object","source":"operations/copy.go:354"}`
	}

	cases := []struct {
		name      string
		kind      rclone.Kind
		res       rclone.Result
		wantCode  string
		wantRetry bool
		wantAband bool
	}{
		{"L20b day 13 evidence: local stand-in file-system error", rclone.KindGCS,
			rclone.Result{Exit: 1, Summary: scanRcloneLog(threeAttempts(errLine(fsErr), fsErr)...)}, faults.CodeDST12, false, false},
		{"line down: DNS lookup fails", rclone.KindGCS,
			rclone.Result{Exit: 1, Summary: scanRcloneLog(threeAttempts(errLine(dnsMsg), "dial tcp: lookup storage.googleapis.com: no such host")...)}, faults.CodeCLD01, true, false},
		{"line down: firewall blocks the connect (text says forbidden)", rclone.KindGCS,
			rclone.Result{Exit: 1, Summary: scanRcloneLog(threeAttempts(errLine(fwMsg), "connectex")...)}, faults.CodeCLD01, true, false},
		{"line down: token fetch times out", rclone.KindGCS,
			rclone.Result{Exit: 1, Summary: scanRcloneLog(threeAttempts(errLine(toMsg), "i/o timeout")...)}, faults.CodeCLD01, true, false},
		{"line down: only on stderr", rclone.KindGCS,
			rclone.Result{Exit: 1, StderrLines: []string{"Failed to create file system: dial tcp: lookup storage.googleapis.com: no such host"}}, faults.CodeCLD01, true, false},
		{"reachable bucket refuses the write", rclone.KindGCS,
			rclone.Result{Exit: 1, Summary: scanRcloneLog(threeAttempts(errLine(denyMsg), "googleapi: Error 403")...)}, faults.CodeCLD05, false, false},
		{"unrecognised refusal stays generic", rclone.KindGCS,
			rclone.Result{Exit: 1, Summary: scanRcloneLog(threeAttempts(errLine("object rejected"), "object rejected")...)}, faults.CodeDST12, false, false},
		{"NAS host gone", rclone.KindSMB,
			rclone.Result{Exit: 1, Summary: scanRcloneLog(threeAttempts(errLine("The network path was not found."), "The network path was not found.")...)}, faults.CodeNAS01, true, false},
		{"service stop kills it", rclone.KindGCS, rclone.Result{Exit: -1, Killed: "stop"}, "", false, true},
		{"step limit kills it", rclone.KindGCS, rclone.Result{Exit: -1, Killed: "wall"}, faults.CodeTOOL02, true, false},
		{"rclone cannot start", rclone.KindGCS, rclone.Result{SpawnErr: errors.New("exec: file not found")}, faults.CodeTOOL03, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, retry, aband := measureFailure(c.kind, c.res, faults.CodeDST12)
			if code != c.wantCode || retry != c.wantRetry || aband != c.wantAband {
				t.Fatalf("measureFailure = (%q, retry %v, abandoned %v), want (%q, %v, %v)", code, retry, aband, c.wantCode, c.wantRetry, c.wantAband)
			}
		})
	}
}
