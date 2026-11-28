package config

import (
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

type saveGuards struct {
	MaxDeleteFiles      int64   `toml:"max_delete_files"`
	MaxDeletePercent    float64 `toml:"max_delete_percent"`
	MinDeleteFloorFiles int64   `toml:"min_delete_floor_files"`
}

type saveConfig struct {
	SchemaVersion int           `toml:"schema_version"`
	FirmName      string        `toml:"firm_name"`
	Source        Source        `toml:"source"`
	FY            FYConfig      `toml:"fy"`
	Cloud         Cloud         `toml:"cloud"`
	NAS           *NAS          `toml:"nas,omitempty"`
	Guards        saveGuards    `toml:"guards"`
	Rclone        Rclone        `toml:"rclone"`
	Jobs          Jobs          `toml:"jobs"`
	Notifications Notifications `toml:"notifications"`
	Dashboard     Dashboard     `toml:"dashboard"`
}

// Save atomically writes cfg as TOML to path.
func Save(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	sc := saveConfig{
		SchemaVersion: cfg.SchemaVersion,
		FirmName:      cfg.FirmName,
		Source:        cfg.Source,
		FY:            cfg.FY,
		Cloud:         cfg.Cloud,
		NAS:           cfg.NAS,
		Guards: saveGuards{
			MaxDeleteFiles:      cfg.Guards.MaxDeleteFiles,
			MaxDeletePercent:    cfg.Guards.MaxDeletePercent.Float(),
			MinDeleteFloorFiles: cfg.Guards.MinDeleteFloorFiles,
		},
		Rclone:        cfg.Rclone,
		Jobs:          cfg.Jobs,
		Notifications: cfg.Notifications,
		Dashboard:     cfg.Dashboard,
	}
	b, err := toml.Marshal(sc)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
