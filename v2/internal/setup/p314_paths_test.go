package setup_test

import (
	"encoding/json"
	"testing"

	"aam/internal/setup"
)

// P314: the answers file takes the paths in their one valid form, whatever slashes or quotes were typed.
func TestP314_AnswersPathsAreCleaned(t *testing.T) {
	raw, _ := json.Marshal(map[string]string{
		"firm_name":    "Firm",
		"source_path":  ` "E:/Data/" `,
		"cloud_bucket": "firm-backup",
		"cloud_prefix": `/clients\firm1/`,
		"nas_path":     `//nas/backups/aam/`,
		"gcs_key_file": `"C:\Keys\aam key.json"`,
	})
	a, err := setup.ParseAnswers(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, got, want string }{
		{"source_path", a.SourcePath, `E:\Data`},
		{"cloud_prefix", a.CloudPrefix, `clients/firm1`},
		{"nas_path", a.NASPath, `\\nas\backups\aam`},
		{"gcs_key_file", a.GCSKeyFile, `C:\Keys\aam key.json`},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}
