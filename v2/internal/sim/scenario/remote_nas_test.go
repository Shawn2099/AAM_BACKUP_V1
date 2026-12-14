//go:build sim

package scenario

import (
	"strings"
	"testing"
)

// TestRemoteNASScenario: lab.nas = "remote" needs the lane's own aam_sim folder on the real share and the
// share login, with wake and shutdown off; the folder and user are refused for a stand-in lane.
func TestRemoteNASScenario(t *testing.T) {
	ok := "[lab]\nnas = \"remote\"\nnas_path = '\\\\HOST\\aam_nas\\aam_sim_L00d'\nnas_user = 'HOST\\aambackup'\n"
	s, err := Parse([]byte(minimal + ok))
	if err != nil {
		t.Fatalf("remote lane refused: %v", err)
	}
	if s.Lab.NASPath != `\\HOST\aam_nas\aam_sim_L00d` || s.Lab.NASUser != `HOST\aambackup` {
		t.Fatalf("lab %+v", s.Lab)
	}
	bad := map[string]string{
		"no path":       minimal + "[lab]\nnas = \"remote\"\nnas_user = 'u'\n",
		"no user":       minimal + "[lab]\nnas = \"remote\"\nnas_path = '\\\\HOST\\aam_nas\\aam_sim_L00d'\n",
		"share root":    minimal + "[lab]\nnas = \"remote\"\nnas_path = '\\\\HOST\\aam_nas'\nnas_user = 'u'\n",
		"real folder":   minimal + "[lab]\nnas = \"remote\"\nnas_path = '\\\\HOST\\aam_nas\\FY26-27'\nnas_user = 'u'\n",
		"versions":      minimal + "[lab]\nnas = \"remote\"\nnas_path = '\\\\HOST\\aam_nas\\_versions'\nnas_user = 'u'\n",
		"dot dot":       minimal + "[lab]\nnas = \"remote\"\nnas_path = '\\\\HOST\\aam_nas\\..\\aam_sim_x'\nnas_user = 'u'\n",
		"not unc":       minimal + "[lab]\nnas = \"remote\"\nnas_path = 'F:\\aam_sim_x'\nnas_user = 'u'\n",
		"stand-in path": minimal + "[lab]\nnas_path = '\\\\HOST\\aam_nas\\aam_sim_L00d'\n",
		"wake on":       strings.Replace(minimal, "[program]\n", "[program]\nwake = true\n", 1) + ok,
	}
	for name, src := range bad {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := CheckRemoteNASPath(`\\HOST\aam_nas\lab\aam_sim_L00d`); err != nil {
		t.Errorf("deeper lane folder refused: %v", err)
	}
}
