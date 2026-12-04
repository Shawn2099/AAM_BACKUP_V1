package rclone_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"aam/internal/rclone"
	"aam/internal/testsupport"
)

func TestRCL027_028_ChildEnv(t *testing.T) {
	parent := []string{"RCLONE_X=1", "rclone_y=2", "RCLONEX=3", "=C:=C:\\", "PATH=p"}
	add := []string{"Path=q", "RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage"}
	got := rclone.ChildEnv(parent, add)
	want := []string{"RCLONEX=3", "=C:=C:\\", "Path=q", "RCLONE_CONFIG_AAM_GCS_TYPE=google cloud storage"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ChildEnv = %v, want %v", got, want)
	}
}

func TestRCL077_ParseVersion(t *testing.T) {
	if v, ok := rclone.ParseVersion([]byte("rclone v1.76.0\r\n- os/version: windows")); !ok || v != "v1.76.0" {
		t.Errorf("got (%q, %v)", v, ok)
	}
	if v, ok := rclone.ParseVersion([]byte("rclone v1.76.0-beta")); !ok || v != "v1.76.0-beta" {
		t.Errorf("got (%q, %v)", v, ok)
	}
	if _, ok := rclone.ParseVersion([]byte("rclone  v1.76.0")); ok {
		t.Error("expected double space to fail")
	}
	if _, ok := rclone.ParseVersion(nil); ok {
		t.Error("expected empty to fail")
	}
}

func TestRCL078_079_080_ParsersAndCheckVersion(t *testing.T) {
	rl, err := rclone.ParseLsjsonRoot([]byte(`[{"Name":".AAM_TARGET_MOUNTED","IsDir":false},{"Name":"FY26-27","IsDir":true}]`))
	if err != nil || !rl.MarkerPresent || rl.Others != 1 {
		t.Errorf("ParseLsjsonRoot = (%+v, %v)", rl, err)
	}
	if _, err := rclone.ParseLsjsonRoot([]byte(`{}`)); !errors.Is(err, rclone.ErrUnparsable) {
		t.Errorf("expected ErrUnparsable, got %v", err)
	}

	sz, err := rclone.ParseSizeJSON([]byte(`{"count":3,"bytes":10,"sizeless":0}`))
	if err != nil || sz.Count != 3 || sz.Bytes != 10 {
		t.Errorf("ParseSizeJSON = (%+v, %v)", sz, err)
	}
	if _, err := rclone.ParseSizeJSON([]byte(`{"count":3}`)); !errors.Is(err, rclone.ErrUnparsable) {
		t.Errorf("expected ErrUnparsable, got %v", err)
	}

	exe := testsupport.BuildFakerclone(t)
	runDir := t.TempDir()
	scriptPath := testsupport.Script{
		Rules: []testsupport.Rule{
			{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.0\n", Times: 1},
			{Cmd: "version", Exit: 0, Stdout: "rclone v1.76.1\n", Times: 1},
			{Cmd: "version", Exit: 1, Times: 1},
		},
	}.Write(t, t.TempDir())
	t.Setenv("AAM_FAKERCLONE_SCRIPT", scriptPath)

	tool := rclone.NewTool(exe, time.Now, time.Second, nil)
	if ver, fault := tool.CheckVersion(context.Background(), runDir); fault != "" || ver != "v1.76.0" {
		t.Errorf("CheckVersion 1 = (%q, %q)", ver, fault)
	}
	if ver, fault := tool.CheckVersion(context.Background(), runDir); fault != "AAM-TOOL-01" || ver != "v1.76.1" {
		t.Errorf("CheckVersion 2 = (%q, %q)", ver, fault)
	}
	if _, fault := tool.CheckVersion(context.Background(), runDir); fault != "AAM-TOOL-03" {
		t.Errorf("CheckVersion 3 fault = %q, want AAM-TOOL-03", fault)
	}
}

func TestRCL081_097_ToolRunLifecycle(t *testing.T) {
	exe := testsupport.BuildFakerclone(t)
	tool := rclone.NewTool(exe, time.Now, 200*time.Millisecond, nil)

	// RCL-097: BadRequest
	if _, err := tool.Run(context.Background(), rclone.Request{Step: "foo", RunDir: t.TempDir(), Args: []string{"version"}}); !errors.Is(err, rclone.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest, got %v", err)
	}

	// RCL-082: missing exe
	missingTool := rclone.NewTool(filepath.Join(t.TempDir(), "missing.exe"), time.Now, time.Second, nil)
	resMissing, err := missingTool.Run(context.Background(), rclone.Request{Step: "version", RunDir: t.TempDir(), Args: []string{"version"}})
	if err != nil || resMissing.SpawnErr == nil || resMissing.SpawnStage != "start" || resMissing.Exit != -1 {
		t.Fatalf("missing exe = (%+v, %v)", resMissing, err)
	}

	// RCL-085: passed deadline
	runDir := t.TempDir()
	resDead, err := tool.Run(context.Background(), rclone.Request{
		Step: "version", RunDir: runDir, Args: []string{"version"}, HardDeadline: time.Now().Add(-time.Second),
	})
	if err != nil || resDead.Killed != "deadline" || resDead.Exit != -1 {
		t.Fatalf("passed deadline = (%+v, %v)", resDead, err)
	}

	// RCL-083: wall kill on hang
	scriptPath := testsupport.Script{
		Rules: []testsupport.Rule{
			{Cmd: "sync", Hang: true, Times: 1},
			{Cmd: "sync", Exit: 0, Stdout: "done\n"},
		},
	}.Write(t, t.TempDir())
	t.Setenv("AAM_FAKERCLONE_SCRIPT", scriptPath)

	resWall, err := tool.Run(context.Background(), rclone.Request{
		Step:   "transfer",
		RunDir: t.TempDir(),
		Args:   []string{"sync", "a", "b"},
		Limit:  300 * time.Millisecond,
	})
	if err != nil || resWall.Killed != "wall" || resWall.Exit != -1 {
		t.Fatalf("wall kill = (%+v, %v)", resWall, err)
	}

	// RCL-081: normal success + commands.jsonl
	rdOK := t.TempDir()
	resOK, err := tool.Run(context.Background(), rclone.Request{
		Step:   "transfer",
		RunDir: rdOK,
		Args:   []string{"sync", "a", "b"},
	})
	if err != nil || resOK.Exit != 0 {
		t.Fatalf("ok run = (%+v, %v)", resOK, err)
	}
	if _, err := os.Stat(filepath.Join(rdOK, "commands.jsonl")); err != nil {
		t.Fatalf("commands.jsonl missing: %v", err)
	}
}

// 2.1 B12: ChildEnv never passes the machine's proxy variables on; the configured proxy (ProxyEnv) is the only one.
func TestM1_ChildEnvProxy(t *testing.T) {
	parent := []string{"http_proxy=http://machine:1", "HTTPS_PROXY=http://machine:1", "No_Proxy=x", "ALL_PROXY=y", "PATH=p"}
	cases := []struct {
		name  string
		proxy string
		want  []string
	}{
		{"none", "", []string{"PATH=p"}},
		{"set", "http://proxy.example.test:3128", []string{"PATH=p", "HTTPS_PROXY=http://proxy.example.test:3128", "HTTP_PROXY=http://proxy.example.test:3128"}},
	}
	for _, c := range cases {
		if got := rclone.ChildEnv(parent, rclone.ProxyEnv(c.proxy)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: ChildEnv = %v, want %v", c.name, got, c.want)
		}
	}
}

// The proxy reaches the environment of the child process only, and the service's own environment is untouched.
func TestM1_RunSetsProxyInChildOnly(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://machine:1")
	cmdExe := os.Getenv("ComSpec")
	if cmdExe == "" {
		t.Skip("needs cmd.exe")
	}
	for _, proxy := range []string{"", "http://proxy.example.test:3128"} {
		dir := t.TempDir()
		tool := rclone.NewTool(cmdExe, nil, time.Second, nil).WithProxy(proxy)
		res, err := tool.Run(context.Background(), rclone.Request{Step: "version", Args: []string{"/c", "set"}, RunDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		out, _ := os.ReadFile(res.StdoutPath)
		text := strings.ToUpper(string(out))
		if proxy == "" {
			if strings.Contains(text, "HTTPS_PROXY=") || strings.Contains(text, "HTTP_PROXY=") {
				t.Errorf("no proxy set, the child still sees one:\n%s", out)
			}
		} else if !strings.Contains(text, "HTTPS_PROXY="+strings.ToUpper(proxy)+"\r\n") || !strings.Contains(text, "HTTP_PROXY="+strings.ToUpper(proxy)+"\r\n") {
			t.Errorf("proxy %q missing in the child environment:\n%s", proxy, out)
		}
		if os.Getenv("HTTPS_PROXY") != "http://machine:1" {
			t.Error("the service's own environment changed")
		}
	}
}
