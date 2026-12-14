package rclone_test

import (
	"testing"

	"aam/internal/rclone"
)

// smbPhraseCase is one sample line for one pattern of the smb table (10 s6.11, rows S1-S5).
type smbPhraseCase struct {
	row     string
	pattern string
	sample  string
	class   string
	code    string
	retry   bool
}

// TestRCL066_SMBPhrasePerPattern feeds one sample per smb pattern (S1-S5) and checks the row it classifies to.
func TestRCL066_SMBPhrasePerPattern(t *testing.T) {
	var cases []smbPhraseCase
	add := func(row, class, code string, retry bool, patterns ...string) {
		for _, p := range patterns {
			cases = append(cases, smbPhraseCase{row: row, pattern: p, sample: p, class: class, code: code, retry: retry})
		}
	}

	add("S1", "disk_full", "AAM-DST-11", false,
		"there is not enough space on the disk",
		"not enough space",
		"disk full",
		"the disk is full",
		"no space left on device",
	)
	add("S2", "smb_host", "AAM-NAS-01", true,
		"the network path was not found",
		"the network location cannot be reached",
		"the remote computer is not available",
		"no such host",
		"dial tcp",
		"connectex",
		"i/o timeout",
		"network is unreachable",
		"no route to host",
		"winerror 53",
		"winerror 1231",
	)
	add("S3", "smb_share", "AAM-NAS-07", true,
		"the specified network name is no longer available",
		"the network name cannot be found",
		"an unexpected network error occurred",
		"the semaphore timeout period has expired",
		"the specified server cannot perform the requested operation",
		"connection reset",
		"winerror 64",
		"winerror 67",
		"winerror 59",
		"winerror 121",
	)
	add("S4", "smb_auth", "AAM-NAS-03", false,
		"the user name or password is incorrect",
		"logon failure",
		"the specified network password is not correct",
		"account is disabled",
		"password has expired",
	)
	add("S5", "listing", "", false,
		"error listing",
		"couldn't list",
		"failed to list",
	)

	for _, c := range cases {
		t.Run(c.row+" "+c.pattern, func(t *testing.T) {
			lines := []rclone.LogLine{{Level: "error", Msg: c.sample}}
			f := rclone.TransportFault(rclone.KindSMB, lines, nil)
			if f.Code != c.code || f.Class != c.class || f.Retryable != c.retry {
				t.Fatalf("sample %q: got %+v, want class %q code %q retryable %v", c.sample, f, c.class, c.code, c.retry)
			}
			if f.Phrase != c.pattern {
				t.Fatalf("sample %q matched phrase %q, want %q", c.sample, f.Phrase, c.pattern)
			}
		})
	}
}

// TestRCL069_SMBAccessDenied covers the S4 access-denied pattern, which only counts on a session-level line (Object empty).
func TestRCL069_SMBAccessDenied(t *testing.T) {
	t.Run("with object is none", func(t *testing.T) {
		lines := []rclone.LogLine{{Level: "error", Msg: "Access is denied.", Object: "x.pdf"}}
		if f := rclone.TransportFault(rclone.KindSMB, lines, nil); f != (rclone.Fault{}) {
			t.Fatalf("per-file access denied matched %+v, want none", f)
		}
	})

	t.Run("without object is NAS-03", func(t *testing.T) {
		lines := []rclone.LogLine{{Level: "error", Msg: "Access is denied."}}
		f := rclone.TransportFault(rclone.KindSMB, lines, nil)
		if f.Code != "AAM-NAS-03" || f.Class != "smb_auth" || f.Retryable {
			t.Fatalf("session access denied got %+v, want AAM-NAS-03 smb_auth not retryable", f)
		}
	})
}
