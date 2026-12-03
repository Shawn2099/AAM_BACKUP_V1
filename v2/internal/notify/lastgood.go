package notify

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/config"
)

// LastGood mirrors Root\last_good_alerts.json (03 s10.7).
type LastGood struct {
	WrittenAt    string   `json:"written_at"`
	FirmName     string   `json:"firm_name"`
	SMTPHost     string   `json:"smtp_host"`
	SMTPPort     int      `json:"smtp_port"`
	SMTPUsername string   `json:"smtp_username"`
	Sender       string   `json:"sender"`
	Alerts       []string `json:"alerts"`
	Reports      []string `json:"reports"`
	// Support is notifications.support: extra recipients of watchdog mail (P94). Absent in older files.
	Support           []string `json:"support,omitempty"`
	PublicURL         string   `json:"public_url"`
	SMTPPasswordDPAPI string   `json:"smtp_password_dpapi"`
}

// WriteLastGood atomically writes Root\last_good_alerts.json.
// If secrets cannot be read, it preserves smtp_password_dpapi from the existing file if present.
func (n *Notifier) WriteLastGood(cfg *config.Config) error {
	if cfg == nil {
		return errors.New("notify: nil config")
	}
	path := n.d.Paths.LastGoodAlerts()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	var encPassword string
	if n.d.Secrets != nil {
		sec, err := n.d.Secrets()
		if err == nil && sec.SMTPPassword != "" && n.d.Protect != nil {
			blob, err := n.d.Protect([]byte(sec.SMTPPassword))
			if err != nil {
				return fmt.Errorf("notify: protect smtp password: %w", err)
			}
			encPassword = base64.StdEncoding.EncodeToString(blob)
		} else if err != nil {
			// Secrets unreadable: preserve existing smtp_password_dpapi if available.
			if raw, rerr := os.ReadFile(path); rerr == nil {
				var prev LastGood
				if json.Unmarshal(raw, &prev) == nil {
					encPassword = prev.SMTPPasswordDPAPI
				}
			}
		}
	}

	alerts := append([]string(nil), cfg.Notifications.Alerts...)
	if alerts == nil {
		alerts = []string{}
	}
	reports := append([]string(nil), cfg.Notifications.Reports...)
	if reports == nil {
		reports = []string{}
	}

	lg := LastGood{
		WrittenAt:         buildinfo.TS(n.now()),
		FirmName:          cfg.FirmName,
		SMTPHost:          cfg.Notifications.SMTPHost,
		SMTPPort:          cfg.Notifications.SMTPPort,
		SMTPUsername:      cfg.Notifications.SMTPUsername,
		Sender:            cfg.Notifications.Sender,
		Alerts:            alerts,
		Reports:           reports,
		Support:           append([]string(nil), cfg.Notifications.Support...),
		PublicURL:         DashboardURL(cfg, n.d.Env),
		SMTPPasswordDPAPI: encPassword,
	}
	data, err := json.MarshalIndent(lg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp := filepath.Join(filepath.Dir(path), "last_good_alerts.json.tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		if n.d.Log != nil {
			n.d.Log.Error("write last_good_alerts.json.tmp failed", applog.KeyEvent, applog.EvMail, "err", err.Error())
		}
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if n.d.Log != nil {
			n.d.Log.Error("rename last_good_alerts.json failed", applog.KeyEvent, applog.EvMail, "err", err.Error())
		}
		return err
	}
	return nil
}

// ReadLastGood reads and decrypts Root\last_good_alerts.json for watchdog fallback mail.
func ReadLastGood(path string, unprotect func([]byte) ([]byte, error)) (LastGood, string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return LastGood{}, "", err
	}
	var lg LastGood
	if err := json.Unmarshal(raw, &lg); err != nil {
		return LastGood{}, "", err
	}
	if lg.SMTPPasswordDPAPI == "" {
		return lg, "", errors.New("notify: last_good_alerts.json has empty smtp_password_dpapi")
	}
	if unprotect == nil {
		return lg, "", errors.New("notify: nil unprotect")
	}
	blob, err := base64.StdEncoding.DecodeString(lg.SMTPPasswordDPAPI)
	if err != nil {
		return lg, "", err
	}
	plain, err := unprotect(blob)
	if err != nil {
		return lg, "", err
	}
	return lg, string(plain), nil
}
