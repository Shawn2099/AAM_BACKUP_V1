package target

import "testing"

func TestMatchTreeRule(t *testing.T) {
	cases := []struct {
		rule, rel string
		dir, want bool
	}{
		{"~$*", "~$ledger.xlsx", false, true},
		{"~$*", "Clients/A/~$Ledger.XLSX", false, true},
		{"~$*", "a~$b.txt", false, false},
		{"~$*", "~$folder", true, false}, // a file rule never matches a folder: rclone copies what is in it
		{"~WRL*.tmp", "~wrl0001.TMP", false, true},
		{"~WRL*.tmp", "x/~WRL1.tmp", false, true},
		{"~WRL*.tmp", "~WRL1.tmp.bak", false, false},
		{"Thumbs.db", "a/b/THUMBS.DB", false, true},
		{"/pagefile.sys", "pagefile.sys", false, true},
		{"/pagefile.sys", "PageFile.SYS", false, true},
		{"/pagefile.sys", "sub/pagefile.sys", false, false},
		{"/pagefile.sys", "pagefile.sys", true, false},
		{"/$RECYCLE.BIN/**", "$Recycle.Bin", true, true},
		{"/$RECYCLE.BIN/**", "$Recycle.Bin", false, false},
		{"/$RECYCLE.BIN/**", "sub/$RECYCLE.BIN", true, false},
		{"/System Volume Information/**", "system volume information", true, true},
		{"/.AAM_TARGET_MOUNTED", ".aam_target_mounted", false, true},
	}
	for _, c := range cases {
		if got := MatchTreeRule(c.rule, c.rel, c.dir); got != c.want {
			t.Errorf("MatchTreeRule(%q, %q, dir=%v) = %v, want %v", c.rule, c.rel, c.dir, got, c.want)
		}
	}
}
