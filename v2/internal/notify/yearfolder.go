package notify

import (
	"encoding/json"

	"aam/internal/config"
)

// yearFolderVars adds the mail variables of AAM-FY-05 and AAM-FY-06 from the row's year folder fact (detail_json
// "year_folder", written by the runner from fy.PlanPass): the folder looked for, the folders found and the source.
func yearFolderVars(vars map[string]string, detail string, cfg *config.Config) {
	if cfg != nil {
		vars["source"] = cfg.Source.Path
	}
	var d struct {
		YearFolder *struct {
			Source  string   `json:"source"`
			Several []string `json:"several"`
		} `json:"year_folder"`
	}
	if detail == "" || json.Unmarshal([]byte(detail), &d) != nil || d.YearFolder == nil {
		return
	}
	if d.YearFolder.Source != "" {
		vars["folder"] = d.YearFolder.Source
	}
	if len(d.YearFolder.Several) > 0 {
		vars["folders"] = ListLine(d.YearFolder.Several, listRuneBudget)
	}
}
