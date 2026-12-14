package restore

import "testing"

// TestDefaultRoot (B5): the restore folder is Restored on the system drive; a bad value falls back to C:.
func TestDefaultRoot(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"C:", `C:\Restored`},
		{"D:", `D:\Restored`},
		{"d:", `d:\Restored`},
		{`E:\`, `E:\Restored`},
		{" D: ", `D:\Restored`},
		{"", `C:\Restored`},
		{"CC:", `C:\Restored`},
		{`\srv\share`, `C:\Restored`},
		{"1:", `C:\Restored`},
	} {
		if got := defaultRootFor(c.in); got != c.want {
			t.Errorf("defaultRootFor(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	t.Setenv("SystemDrive", "F:")
	if got := DefaultRoot(); got != `F:\Restored` {
		t.Errorf("DefaultRoot with SystemDrive=F: = %q", got)
	}
}
