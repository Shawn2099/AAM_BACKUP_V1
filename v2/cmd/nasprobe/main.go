//go:build windows

// Command nasprobe checks a NAS login exactly as the product makes it: winsys.WNetAddConnection(remote,
// user, password, true) (flags 0, no drive letter), then writes and deletes one 1-byte file on the share,
// then winsys.WNetCancelConnection. It prints only Win32 codes and step names, never the password.
//
// It was first used on 2026-12-04 to show that the product's call works as SYSTEM against the real NAS and
// that the lab's Win32 86 came from the freshly added stand-in address (docs/experiments/
// 2026-12-04_l00c_trialbox.md, "NAS connect probe").
//
// Usage:
//
//	nasprobe -remote \\HOST\share -user aambackup [-qualify] -pwfile C:\secure\pw.txt
//
//	-qualify   pass the user as HOST\user (HOST taken from -remote) instead of the bare name
//	-subdir    a folder below the share (one name starting with aam_sim, e.g. a harness lane's folder): it is
//	           made if missing (and kept), and the test file is written and deleted inside it instead
//	-pwfile    a file holding the password (one line; a trailing CR/LF and a UTF-8 BOM are stripped). The
//	           probe deletes it right after reading it. Put it in a folder only Administrators and SYSTEM can
//	           read.
//
// Exit status: 0 when connect, write, delete and cancel all returned 0; 1 otherwise; 2 on bad arguments.
//
// Run it as SYSTEM (the product's service account) with a one-shot scheduled task, from an elevated
// PowerShell, for example:
//
//	$dir = 'C:\nasprobe_tmp'   # restrict: icacls $dir /inheritance:r /grant:r Administrators:F SYSTEM:F
//	Set-Content -NoNewline -Encoding ascii "$dir\pw.txt" '<password>'
//	$a = New-ScheduledTaskAction -Execute 'cmd.exe' -Argument "/c `"$dir\nasprobe.exe`" -remote \\HOST\share -user aambackup -pwfile $dir\pw.txt > $dir\out.txt 2>&1"
//	Register-ScheduledTask -TaskName nasprobe_once -Action $a -User SYSTEM -RunLevel Highest -Force | Out-Null
//	Start-ScheduledTask -TaskName nasprobe_once; Start-Sleep 15; Get-Content "$dir\out.txt"
//	Unregister-ScheduledTask -TaskName nasprobe_once -Confirm:$false
//
// Then remove the folder. Build: from v2, `go build -o nasprobe.exe ./cmd/nasprobe`.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aam/internal/winsys"
)

func code(err error) string {
	if err == nil {
		return "0"
	}
	if n, ok := winsys.ErrnoOf(err); ok {
		return fmt.Sprint(n)
	}
	return "error (not a Win32 code)"
}

func main() {
	remote := flag.String("remote", "", `\\HOST\share`)
	user := flag.String("user", "", "NAS user (bare name)")
	qualify := flag.Bool("qualify", false, `pass the user as HOST\user`)
	pwfile := flag.String("pwfile", "", "file holding the password; deleted after reading")
	subdir := flag.String("subdir", "", "folder below the share (aam_sim...) to make and write the test file in")
	flag.Parse()
	if !strings.HasPrefix(*remote, `\\`) || *user == "" || *pwfile == "" ||
		(*subdir != "" && (!strings.HasPrefix(strings.ToLower(*subdir), "aam_sim") || strings.ContainsAny(*subdir, `\/:.`))) {
		fmt.Fprintln(os.Stderr, `usage: nasprobe -remote \\HOST\share -user U [-qualify] [-subdir aam_sim...] -pwfile F`)
		os.Exit(2)
	}
	b, err := os.ReadFile(*pwfile)
	_ = os.Remove(*pwfile)
	if err != nil {
		fmt.Println("read pwfile: failed")
		os.Exit(2)
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	pw := strings.TrimRight(string(b), "\r\n")
	u := *user
	if *qualify {
		host := strings.SplitN(strings.TrimPrefix(*remote, `\\`), `\`, 2)[0]
		u = host + `\` + u
	}
	fmt.Printf("%s remote %s user %s\n", time.Now().Format("15:04:05"), *remote, u)
	ok := true
	cerr := winsys.WNetAddConnection(*remote, u, pw, true)
	fmt.Println("connect:", code(cerr))
	if cerr != nil {
		os.Exit(1)
	}
	dir := *remote
	if *subdir != "" {
		dir = filepath.Join(*remote, *subdir)
		merr := os.MkdirAll(dir, 0o755)
		fmt.Println("mkdir "+*subdir+":", code(merr))
		ok = ok && merr == nil
	}
	f := filepath.Join(dir, fmt.Sprintf("nasprobe_%d.tmp", time.Now().UnixNano()))
	werr := os.WriteFile(f, []byte{'x'}, 0o644)
	fmt.Println("write:", code(werr))
	ok = ok && werr == nil
	if werr == nil {
		derr := os.Remove(f)
		fmt.Println("delete:", code(derr))
		ok = ok && derr == nil
	}
	xerr := winsys.WNetCancelConnection(*remote, true)
	fmt.Println("cancel:", code(xerr))
	if !ok || xerr != nil {
		os.Exit(1)
	}
}
