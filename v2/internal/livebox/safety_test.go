//go:build livebox

package livebox

// Tests for safety.go: one passing case and one refusing case per S-GO-* rule (LB-SAF-01..15),
// plus path normalisation (LB-SAF-16..18). Every case starts from saftBaseline, which passes all
// rules, so a refusal can only come from the one fact a case changes.
//
// The owner override is asserted in LB-SAF-12: C: free floor 5 GB, lane root cap 20 GB, and the
// dev limits 0.5 GB free / 0.4 GB lane (-lb.dev only).

import (
	"strings"
	"testing"
	"time"

	"aam/internal/nas"
)

const (
	saftBox  = "192.168.1.50"
	saftLane = `C:\AAMLivebox\20261229-1000\s14`
	saftNAS  = `\\192.168.1.50\C$\AAMLivebox\20261229-1000\s14\nas`
	saftHash = "3f1c9a0d2b7e4f6a8c5d1e0b9a7f6e5d4c3b2a1908f7e6d5c4b3a2918070605f"
)

var (
	saftIST = time.FixedZone("IST", 5*3600+30*60)
	saftNow = time.Date(2026, 12, 29, 10, 0, 0, 0, saftIST)
)

// saftBaseline returns a context that passes every rule. Each test changes one fact at a time.
func saftBaseline(t *testing.T) SafetyContext {
	t.Helper()
	spies, err := NewNASSpies(NASSpyConfig{
		BoxIP:   saftBox,
		NASHost: "aam-nas",
		WoLMAC:  "00:11:22:aa:bb:cc",
		Now:     func() time.Time { return saftNow },
	})
	if err != nil {
		t.Fatalf("NewNASSpies: %v", err)
	}
	nasDeps := spies.Deps(nas.Deps{ClockResult: func() string { return "OK" }})
	free := int64(6 * SafetyGB)
	lane := int64(1 * SafetyGB)
	procs := 1
	return SafetyContext{
		BoxIP:          saftBox,
		ExpectedCommit: "abcdef1234567890",
		BuiltFrom:      "abcdef1234567890",
		BuiltDirty:     "0",

		LaneRoot: saftLane,
		SandboxPaths: map[string]string{
			"source":   saftLane + `\source`,
			"bucket":   saftLane + `\bucket`,
			"nas":      saftNAS,
			"evidence": saftLane + `\evidence`,
		},
		ProductionRoots: []string{`C:\AAMProd\source`, `D:\AAMNAS`},
		ProgramDataAAM:  `C:\ProgramData\AAM`,
		FirstFY:         "FY26-27",
		FYLeaves:        []string{"FY26-27", "FY27-28"},

		AppConfigPath:        saftLane + `\config.toml`,
		LaneConfigPath:       saftLane + `\config.toml`,
		RcloneExePath:        saftLane + `\rclone.exe`,
		LaneRcloneExePath:    saftLane + `\rclone.exe`,
		RcloneSHA256:         saftHash,
		ExpectedRcloneSHA256: saftHash,

		AamBackupActions:      []string{"query"},
		AamBackupActionsKnown: true,

		SMTPHost:       "127.0.0.1",
		MailSeamSet:    true,
		Recipients:     []string{"alerts@aam-lane.invalid", "reports@aam-lane.invalid"},
		HealthcheckURL: "",

		CloudIsHarnessAdapter: true,
		CloudRemoteType:       "local",
		CloudRoot:             saftLane + `\bucket`,
		EnvList:               []string{"RCLONE_CONFIG_AAM_GCS_TYPE=local", `PATH=C:\Windows\System32`},

		ClockURLs:     []string{"http://127.0.0.1:18080/"},
		NASPath:       saftNAS,
		OutboundDials: []string{"127.0.0.1:18080", "192.168.1.50:445"},

		NASDeps:    nasDeps,
		SpyWitness: spies,

		ProductionLockPath: `C:\AAMBackup\run.lock`,
		LockExists:         func(string) bool { return false },
		Now:                saftNow,
		ProductionJobs: []SafetyProdJob{
			{Name: "cloud", Spec: "daily 02:01"},
			{Name: "nas", Spec: "daily 21:01"},
		},

		FreeBytesC:       &free,
		LaneRootBytes:    &lane,
		LaneProcessCount: &procs,

		Argvs: [][]string{
			{"rclone", "sync", saftLane + `\source`, saftLane + `\bucket`, "--backup-dir", saftLane + `\bucket\_versions`},
			{"rclone", "sync", saftNAS, "aam_gcs:bucket"},
		},
	}
}

// saftStatus returns the result of one rule from a RunSafety run.
func saftStatus(t *testing.T, c SafetyContext, rule string) Result {
	t.Helper()
	for _, r := range RunSafety(c) {
		if r.Rule == rule {
			return r
		}
	}
	t.Fatalf("rule %s missing from RunSafety output", rule)
	return Result{}
}

func saftWant(t *testing.T, c SafetyContext, rule, want string) {
	t.Helper()
	r := saftStatus(t, c, rule)
	if r.Status != want {
		t.Fatalf("%s: status %q, want %q (message: %q)", rule, r.Status, want, r.Message)
	}
}

// saftCases runs each mutation on a fresh baseline and expects the rule to refuse (or pause).
func saftCases(t *testing.T, rule, want string, cases []struct {
	name string
	mut  func(*SafetyContext)
}) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := saftBaseline(t)
			tc.mut(&c)
			saftWant(t, c, rule, want)
		})
	}
}

// LB-SAF-00: the baseline passes every rule, so every "ok" case below is meaningful.
func TestSafetyBaselinePassesEveryRule(t *testing.T) {
	for _, r := range RunSafety(saftBaseline(t)) {
		if r.Status != SafetyOK {
			t.Errorf("baseline: %s status %q (%s)", r.Rule, r.Status, r.Message)
		}
	}
	if err := SafetyAbortErr(RunSafety(saftBaseline(t))); err != nil {
		t.Errorf("baseline abort: %v", err)
	}
	if p := SafetyPauses(RunSafety(saftBaseline(t))); len(p) != 0 {
		t.Errorf("baseline pauses: %+v", p)
	}
}

// LB-SAF-00b: an empty context refuses every rule (or pauses on S-GO-10/11). Nothing passes by default.
func TestSafetyEmptyContextFailsClosed(t *testing.T) {
	for _, r := range RunSafety(SafetyContext{}) {
		if r.Status == SafetyOK {
			t.Errorf("empty context: %s passed, must fail closed", r.Rule)
		}
	}
}

// LB-SAF-01 S-GO-1: build commit equals the expected commit and the tree was clean.
func TestLBSAF01_S1BuildCommitAndClean(t *testing.T) {
	c := saftBaseline(t)
	c.BuiltFrom = "abcdef1234567890"
	c.ExpectedCommit = "abcdef1"
	saftWant(t, c, "S-GO-1", SafetyOK)

	saftCases(t, "S-GO-1", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"dirty tree", func(c *SafetyContext) { c.BuiltDirty = "1" }},
		{"different commit", func(c *SafetyContext) { c.BuiltFrom = "fedcba0987654321" }},
		{"expected commit not supplied", func(c *SafetyContext) { c.ExpectedCommit = "" }},
		{"build sha not supplied", func(c *SafetyContext) { c.BuiltFrom = "" }},
		{"dirty flag not supplied", func(c *SafetyContext) { c.BuiltDirty = "" }},
	})
}

// LB-SAF-02 S-GO-2: every sandbox path lies under C:\AAMLivebox\<stamp>\<lane>.
func TestLBSAF02_S2PathsUnderLaneRoot(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-2", SafetyOK)

	saftCases(t, "S-GO-2", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"lane root is not two segments below C:\\AAMLivebox", func(c *SafetyContext) { c.LaneRoot = `C:\AAMLivebox\20261229-1000` }},
		{"lane root on another drive", func(c *SafetyContext) { c.LaneRoot = `D:\AAMLivebox\20261229-1000\s14` }},
		{"sandbox path outside the lane", func(c *SafetyContext) { c.SandboxPaths["source"] = `C:\AAMLivebox\other\source` }},
		{"sandbox path escapes with ..", func(c *SafetyContext) {
			c.SandboxPaths["bucket"] = saftLane + `\..\..\other\bucket`
		}},
		{"no sandbox paths supplied", func(c *SafetyContext) { c.SandboxPaths = nil }},
	})
}

// LB-SAF-03 S-GO-3: no sandbox path is under a production root (C:\AAMBackup, ProgramData AAM, -lb.prod-roots).
func TestLBSAF03_S3NotProduction(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-3", SafetyOK)

	saftCases(t, "S-GO-3", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"sandbox under C:\\AAMBackup", func(c *SafetyContext) { c.SandboxPaths["evidence"] = `C:\AAMBackup\evidence` }},
		{"sandbox under ProgramData AAM", func(c *SafetyContext) { c.SandboxPaths["evidence"] = `C:\ProgramData\AAM\x` }},
		{"sandbox equals an injected production root", func(c *SafetyContext) { c.SandboxPaths["source"] = `D:\AAMNAS` }},
		{"sandbox reaches production via UNC admin share", func(c *SafetyContext) {
			c.SandboxPaths["nas"] = `\\192.168.1.50\C$\AAMBackup\nas`
		}},
		{"production roots not supplied (fail closed)", func(c *SafetyContext) { c.ProductionRoots = nil }},
	})
}

// LB-SAF-04 S-GO-4: FY folders are only the start-derived set (first FY and the next three).
func TestLBSAF04_S4FYLeaves(t *testing.T) {
	c := saftBaseline(t)
	c.FYLeaves = []string{"FY26-27", "FY29-30"}
	saftWant(t, c, "S-GO-4", SafetyOK)

	got := SafetySandboxLeavesFrom("FY26-27", 4)
	want := []string{"FY26-27", "FY27-28", "FY28-29", "FY29-30"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("SafetySandboxLeavesFrom FY26-27: %v, want %v", got, want)
	}
	wrap := SafetySandboxLeavesFrom("FY98-99", 4)
	if strings.Join(wrap, ",") != "FY98-99,FY99-00,FY00-01,FY01-02" {
		t.Errorf("SafetySandboxLeavesFrom FY98-99 wrap: %v", wrap)
	}
	if SafetySandboxLeavesFrom("2026-27", 4) != nil {
		t.Errorf("malformed first FY must give nil")
	}

	saftCases(t, "S-GO-4", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"FY before the start", func(c *SafetyContext) { c.FYLeaves = []string{"FY25-26"} }},
		{"fifth year beyond the sandbox", func(c *SafetyContext) { c.FYLeaves = []string{"FY30-31"} }},
		{"FY leaves not supplied (fail closed)", func(c *SafetyContext) { c.FYLeaves = nil }},
		{"first FY not supplied (fail closed)", func(c *SafetyContext) { c.FirstFY = "" }},
	})
}

// LB-SAF-05 S-GO-5: the app config is the lane config; the rclone exe is the lane copy with the pinned hash.
func TestLBSAF05_S5ConfigAndRcloneBinding(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-5", SafetyOK)

	saftCases(t, "S-GO-5", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"app holds a different config", func(c *SafetyContext) { c.AppConfigPath = `C:\AAMBackup\config.toml` }},
		{"lane config outside the lane", func(c *SafetyContext) {
			c.LaneConfigPath = `C:\AAMLivebox\other\config.toml`
			c.AppConfigPath = c.LaneConfigPath
		}},
		{"rclone is the production copy", func(c *SafetyContext) { c.RcloneExePath = `C:\Program Files\rclone\rclone.exe` }},
		{"rclone sha256 is not the pinned hash", func(c *SafetyContext) { c.RcloneSHA256 = strings.Repeat("0", 64) }},
		{"pinned hash not supplied (fail closed)", func(c *SafetyContext) { c.ExpectedRcloneSHA256 = "" }},
	})
}

// LB-SAF-06 S-GO-6: the AamBackup service is only queried, never started, stopped or changed.
func TestLBSAF06_S6ServiceUntouched(t *testing.T) {
	c := saftBaseline(t)
	c.AamBackupActions = []string{"query", "QUERY"}
	saftWant(t, c, "S-GO-6", SafetyOK)

	saftCases(t, "S-GO-6", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"service started", func(c *SafetyContext) { c.AamBackupActions = []string{"query", "start"} }},
		{"service stopped", func(c *SafetyContext) { c.AamBackupActions = []string{"stop"} }},
		{"service actions not recorded (fail closed)", func(c *SafetyContext) { c.AamBackupActionsKnown = false }},
	})
}

// LB-SAF-07 S-GO-7: mail goes only to the lane sink on 127.0.0.1 and only to .invalid recipients.
func TestLBSAF07_S7Notifications(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-7", SafetyOK)

	saftCases(t, "S-GO-7", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"smtp host is a real provider", func(c *SafetyContext) { c.SMTPHost = "smtp.gmail.com" }},
		{"smtp host is localhost (must be the literal 127.0.0.1)", func(c *SafetyContext) { c.SMTPHost = "localhost" }},
		{"mail seam not set to the sink", func(c *SafetyContext) { c.MailSeamSet = false }},
		{"healthcheck url set", func(c *SafetyContext) { c.HealthcheckURL = "https://hc-ping.com/abc" }},
		{"real recipient domain", func(c *SafetyContext) { c.Recipients = []string{"ops@example.com"} }},
		{".invalid as a prefix, not a TLD", func(c *SafetyContext) { c.Recipients = []string{"a@b.invalid.com"} }},
		{"no recipients (fail closed)", func(c *SafetyContext) { c.Recipients = nil }},
	})
}

// LB-SAF-08 S-GO-8: the cloud target is the harness adapter, TYPE=local, under the lane root.
func TestLBSAF08_S8CloudTargetLocal(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-8", SafetyOK)

	saftCases(t, "S-GO-8", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"cloud remote type is gcs", func(c *SafetyContext) { c.CloudRemoteType = "gcs" }},
		{"env selects Google Cloud Storage", func(c *SafetyContext) {
			c.EnvList = append(c.EnvList, "RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage")
		}},
		{"cloud target is not the harness adapter", func(c *SafetyContext) { c.CloudIsHarnessAdapter = false }},
		{"cloud root outside the lane", func(c *SafetyContext) { c.CloudRoot = `C:\AAMBackup\bucket` }},
		{"env not supplied (fail closed)", func(c *SafetyContext) { c.EnvList = nil }},
	})
}

// LB-SAF-09 S-GO-9: every nas.Deps seam is set and the spy witness vouches for them.
func TestLBSAF09_S9SpyDepsOnly(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-9", SafetyOK)

	saftCases(t, "S-GO-9", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"no spy witness", func(c *SafetyContext) { c.SpyWitness = nil }},
		{"typed-nil spy set is not a spy", func(c *SafetyContext) {
			var s *NASSpies
			c.SpyWitness = s
		}},
		{"Dial is nil", func(c *SafetyContext) { c.NASDeps.Dial = nil }},
		{"RunTool is nil (real shutdown.exe would be reachable)", func(c *SafetyContext) { c.NASDeps.RunTool = nil }},
		{"SendUDP is nil", func(c *SafetyContext) { c.NASDeps.SendUDP = nil }},
		{"WNet is nil", func(c *SafetyContext) { c.NASDeps.WNet = nil }},
		{"ClockResult is nil", func(c *SafetyContext) { c.NASDeps.ClockResult = nil }},
	})
}

// LB-SAF-10 S-GO-10: a production lock pauses the lane (the production Python service is still live).
func TestLBSAF10_S10ProductionLockPauses(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-10", SafetyOK)

	c := saftBaseline(t)
	c.LockExists = func(p string) bool { return p == `C:\AAMBackup\run.lock` }
	saftWant(t, c, "S-GO-10", SafetyPause)

	c = saftBaseline(t)
	c.LockExists = nil
	saftWant(t, c, "S-GO-10", SafetyRefuse)

	c = saftBaseline(t)
	c.ProductionLockPath = ""
	saftWant(t, c, "S-GO-10", SafetyRefuse)
}

// LB-SAF-11 S-GO-11: a production cron firing within 30 minutes of the lane clock pauses the lane.
func TestLBSAF11_S11ProductionScheduleWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 29, h, m, 0, 0, saftIST) }

	c := saftBaseline(t)
	c.Now = at(10, 0)
	saftWant(t, c, "S-GO-11", SafetyOK)

	c = saftBaseline(t)
	c.Now = at(1, 20) // 02:01 is 41 min away: outside the window
	saftWant(t, c, "S-GO-11", SafetyOK)

	c = saftBaseline(t)
	c.Now = at(1, 45) // 02:01 is 16 min away
	saftWant(t, c, "S-GO-11", SafetyPause)

	c = saftBaseline(t)
	c.Now = at(1, 31) // exactly 30 min away: inside the closed window
	saftWant(t, c, "S-GO-11", SafetyPause)

	c = saftBaseline(t)
	c.Now = at(20, 45) // 21:01 is 16 min away
	saftWant(t, c, "S-GO-11", SafetyPause)

	c = saftBaseline(t)
	c.Now = time.Time{}
	saftWant(t, c, "S-GO-11", SafetyRefuse)

	c = saftBaseline(t)
	c.ProductionJobs = []SafetyProdJob{{Name: "cloud", Spec: "every blue moon"}}
	saftWant(t, c, "S-GO-11", SafetyRefuse)
}

// LB-SAF-12 S-GO-12: owner override. C: free >= 5 GB, lane root <= 20 GB. Dev (-lb.dev): 0.5 GB / 0.4 GB.
func TestLBSAF12_S12DiskLimitsOwnerOverride(t *testing.T) {
	if SafetyMinFreeBytesC != 5*SafetyGB {
		t.Fatalf("C: floor is %d bytes, owner override is 5 GB", SafetyMinFreeBytesC)
	}
	if SafetyMaxLaneRootBytes != 20*SafetyGB {
		t.Fatalf("lane cap is %d bytes, owner override is 20 GB", SafetyMaxLaneRootBytes)
	}
	if SafetyDevMinFreeBytesC != SafetyGB/2 {
		t.Fatalf("dev C: floor is %d bytes, want 0.5 GB", SafetyDevMinFreeBytesC)
	}
	if d := float64(SafetyDevMaxLaneRootBytes) / SafetyGB; d < 0.399 || d > 0.401 {
		t.Fatalf("dev lane cap is %.4f GB, want 0.4", d)
	}

	at := func(free, lane int64, dev bool) SafetyContext {
		c := saftBaseline(t)
		c.FreeBytesC = &free
		c.LaneRootBytes = &lane
		c.Dev = dev
		return c
	}
	gb := int64(SafetyGB)

	// Production mode.
	saftWant(t, at(6*gb, 1*gb, false), "S-GO-12", SafetyOK)
	saftWant(t, at(5*gb, 20*gb, false), "S-GO-12", SafetyOK) // exactly at both limits
	saftWant(t, at(4*gb, 1*gb, false), "S-GO-12", SafetyRefuse)
	saftWant(t, at(5*gb-1, 1*gb, false), "S-GO-12", SafetyRefuse)
	saftWant(t, at(6*gb, 21*gb, false), "S-GO-12", SafetyRefuse)

	// Dev mode: a 6 GB disk does not make a 1 GB lane legal on the dev PC (cap 0.4 GB).
	saftWant(t, at(gb/2, int64(SafetyDevMaxLaneRootBytes), true), "S-GO-12", SafetyOK)
	saftWant(t, at(gb/2-1, 1024, true), "S-GO-12", SafetyRefuse)
	saftWant(t, at(6*gb, int64(SafetyDevMaxLaneRootBytes)+1, true), "S-GO-12", SafetyRefuse)
	saftWant(t, at(6*gb, 1*gb, true), "S-GO-12", SafetyRefuse)

	c := saftBaseline(t)
	c.FreeBytesC = nil
	saftWant(t, c, "S-GO-12", SafetyRefuse) // fail closed
	c = saftBaseline(t)
	c.LaneRootBytes = nil
	saftWant(t, c, "S-GO-12", SafetyRefuse) // fail closed
}

// LB-SAF-13 S-GO-13: at most 3 lane processes (livebox.test.exe).
func TestLBSAF13_S13LaneProcessCount(t *testing.T) {
	for _, n := range []int{0, 1, 3} {
		c := saftBaseline(t)
		v := n
		c.LaneProcessCount = &v
		saftWant(t, c, "S-GO-13", SafetyOK)
	}
	c := saftBaseline(t)
	four := 4
	c.LaneProcessCount = &four
	saftWant(t, c, "S-GO-13", SafetyRefuse)

	c = saftBaseline(t)
	c.LaneProcessCount = nil
	saftWant(t, c, "S-GO-13", SafetyRefuse)
}

// LB-SAF-14 S-GO-15: every path token in every argv (argv[0] excluded) is under the lane root.
func TestLBSAF14_S15ArgvPathsUnderLaneRoot(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-15", SafetyOK)

	saftCases(t, "S-GO-15", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"drive path outside the lane", func(c *SafetyContext) {
			c.Argvs = [][]string{{"rclone", "copy", `C:\AAMBackup\source`, "x"}}
		}},
		{"forward-slash drive path outside the lane", func(c *SafetyContext) {
			c.Argvs = [][]string{{"rclone", "copy", "C:/AAMBackup/source", "x"}}
		}},
		{"UNC path to another host", func(c *SafetyContext) {
			c.Argvs = [][]string{{"rclone", "sync", `\\10.9.9.9\C$\AAMLivebox\20261229-1000\s14\nas`, "x"}}
		}},
		{"path inside a flag value", func(c *SafetyContext) {
			c.Argvs = [][]string{{"rclone", "sync", "--backup-dir=D:\\AAMNAS\\versions"}}
		}},
		{"argv not supplied (fail closed, lane root empty)", func(c *SafetyContext) { c.LaneRoot = "" }},
	})

	// argv[0] is the tool and is not checked as a path (the lane's own rclone exe sits under the root anyway).
	c := saftBaseline(t)
	c.Argvs = [][]string{{`C:\AAMLivebox\20261229-1000\s14\rclone.exe`, "version"}}
	saftWant(t, c, "S-GO-15", SafetyOK)
}

// LB-SAF-14b FINDING (product or harness question, see report): the shutdown argv the product logs
// carries the bare machine target \\<box IP>, which is not a file path. S-GO-15 reads it as a path,
// finds it outside the lane root, and refuses. This test pins the expected behaviour: a bare machine
// name is not a path token and must not refuse.
func TestLBSAF14FINDING_BareMachineTargetIsNotAPath(t *testing.T) {
	c := saftBaseline(t)
	c.Argvs = [][]string{{"shutdown", "/m", `\\192.168.1.50`, "/s", "/t", "60", "/f"}}
	saftWant(t, c, "S-GO-15", SafetyOK)
}

// LB-SAF-15 S-GO-NET: clock checker URLs are loopback, the NAS is the box IP on port 445, and no other
// outbound dial is seen.
func TestLBSAF15_SGONetLoopbackOnly(t *testing.T) {
	saftWant(t, saftBaseline(t), "S-GO-NET", SafetyOK)

	c := saftBaseline(t)
	c.OutboundDials = []string{"localhost:8080", "192.168.1.50:445"}
	saftWant(t, c, "S-GO-NET", SafetyOK)

	saftCases(t, "S-GO-NET", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"clock checker points at Google", func(c *SafetyContext) { c.ClockURLs = []string{"http://8.8.8.8/"} }},
		{"NAS path on another host", func(c *SafetyContext) {
			c.NASPath = `\\192.168.1.99\C$\AAMLivebox\20261229-1000\s14\nas`
		}},
		{"NAS path is not UNC", func(c *SafetyContext) { c.NASPath = `C:\AAMLivebox\nas` }},
		{"outbound dial to the internet", func(c *SafetyContext) { c.OutboundDials = append(c.OutboundDials, "142.250.1.1:443") }},
		{"outbound dial to the NAS on another port", func(c *SafetyContext) { c.OutboundDials = append(c.OutboundDials, "192.168.1.50:80") }},
		{"dial address without a port", func(c *SafetyContext) { c.OutboundDials = append(c.OutboundDials, "192.168.1.50") }},
		{"clock URLs not supplied (fail closed)", func(c *SafetyContext) { c.ClockURLs = nil }},
	})
}

// LB-SAF-16: path normalisation of UNC admin shares. A loopback admin share maps to its drive
// path. The box's own LAN address maps only when BoxIP is supplied. Any other host never maps.
func TestLBSAF16_UNCAdminShareNormalisation(t *testing.T) {
	if got := SafetyNormPath(`\\127.0.0.1\C$\AAMLivebox\S\L`); got != `c:\aamlivebox\s\l` {
		t.Errorf("loopback admin share: %q", got)
	}
	if got := SafetyNormPath(`"C:/AAMLivebox/S/L/"`); got != `c:\aamlivebox\s\l` {
		t.Errorf("quoted forward-slash path: %q", got)
	}

	// The LAN admin share maps only with the box IP, so the same sandbox path is refused without it.
	c := saftBaseline(t)
	c.BoxIP = ""
	saftWant(t, c, "S-GO-2", SafetyRefuse)

	c = saftBaseline(t)
	c.SandboxPaths["nas"] = `\\10.9.9.9\C$\AAMLivebox\20261229-1000\s14\nas`
	saftWant(t, c, "S-GO-2", SafetyRefuse)

	c = saftBaseline(t)
	c.SandboxPaths["nas"] = `\\192.168.1.50\C$\AAMLivebox\20261229-1000\s14\nas`
	saftWant(t, c, "S-GO-2", SafetyOK)
}

// LB-SAF-17: `..` is resolved before comparison, so an escape out of the lane is seen as the real path.
func TestLBSAF17_DotDotResolvedBeforeCompare(t *testing.T) {
	if got := SafetyNormPath(`C:\AAMLivebox\s\l\..\..\..\AAMBackup\db`); got != `c:\aambackup\db` {
		t.Errorf("escape to production: %q, want c:\\aambackup\\db", got)
	}
	if got := SafetyNormPath(`C:\AAMLivebox\s\l\nas\..\nas2`); got != `c:\aamlivebox\s\l\nas2` {
		t.Errorf("dot-dot inside the lane: %q", got)
	}

	c := saftBaseline(t)
	c.SandboxPaths["evidence"] = `C:\AAMLivebox\20261229-1000\s14\..\..\..\AAMBackup\db`
	saftWant(t, c, "S-GO-2", SafetyRefuse)
	saftWant(t, c, "S-GO-3", SafetyRefuse)

	c = saftBaseline(t)
	c.SandboxPaths["evidence"] = saftLane + `\..\other\evidence`
	saftWant(t, c, "S-GO-2", SafetyRefuse)
}

// LB-SAF-18: a prefix sibling (lane2 next to lane) is not under the lane root.
func TestLBSAF18_PrefixSiblingIsNotUnder(t *testing.T) {
	root := `C:\AAMLivebox\s\lane`
	if SafetyPathUnder(`C:\AAMLivebox\s\lane2\x`, root) {
		t.Errorf("lane2 counted as under lane")
	}
	if SafetyPathUnder(`C:\AAMLivebox\s\lane-old`, root) {
		t.Errorf("lane-old counted as under lane")
	}
	if !SafetyPathUnder(root, root) {
		t.Errorf("the root itself must count as under")
	}
	if !SafetyPathUnder(`C:\AAMLivebox\s\lane\x`, `C:\AAMLivebox\s\lane\`) {
		t.Errorf("trailing backslash on the root must not change the answer")
	}

	c := saftBaseline(t)
	c.SandboxPaths["evidence"] = saftLane + `2\evidence`
	saftWant(t, c, "S-GO-2", SafetyRefuse)
}

// S-GO-4 in the whole-drive lane (2.1 LB): the seeded Client_### folders pass, anything else still refuses, and a
// year-mode lane gets no such allowance.
func TestLBSAF04_S4WholeDriveLeaves(t *testing.T) {
	c := saftBaseline(t)
	c.WholeDrive = true
	c.FYLeaves = []string{"Client_000", "Client_011", "Large", "Late", "FY26-27"}
	saftWant(t, c, "S-GO-4", SafetyOK)

	saftCases(t, "S-GO-4", SafetyRefuse, []struct {
		name string
		mut  func(*SafetyContext)
	}{
		{"year mode gets no Client_ allowance", func(c *SafetyContext) { c.WholeDrive = false; c.FYLeaves = []string{"Client_000"} }},
		{"a folder that is neither", func(c *SafetyContext) { c.FYLeaves = []string{"Client_000", "Documents"} }},
		{"a year before the start", func(c *SafetyContext) { c.FYLeaves = []string{"FY25-26"} }},
		{"Client_ with the wrong digits", func(c *SafetyContext) { c.FYLeaves = []string{"Client_1"} }},
		{"a folder named like a client but not one", func(c *SafetyContext) { c.FYLeaves = []string{"Clientele"} }},
	})
}
