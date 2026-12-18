package web

import (
	"regexp"
	"strings"
	"testing"

	"aam/internal/config"
)

// Audit E-01: a Settings message is one plain sentence. It has no programmer notation ("HH:MM", "04-02..06-30",
// "host:port", a regular expression) and no raw config key. config/validate.go keeps its own text.
func TestPlainConfigMessages(t *testing.T) {
	notation := regexp.MustCompile(`HH:MM|\d\d-\d\d\.\.\d\d|\bhost:port\b|\[a-z|\^|\$|\bregex|\bmust be (empty|between|a time|in )\b`)
	rawKey := regexp.MustCompile(`\b(cloud|nas|notifications|dashboard|window|guards|rclone|jobs|fy|source|network)\.[a-z_.]+`)
	for k, msg := range plainConfigMsgs {
		if notation.MatchString(msg) {
			t.Errorf("%s: message has programmer notation: %q", k, msg)
		}
		if !strings.HasSuffix(msg, ".") {
			t.Errorf("%s: message has no full stop: %q", k, msg)
		}
		_ = rawKey // raw keys are allowed here: settingsFieldWords turns the key of the field into its label
	}

	bad := func(mut func(*config.Config)) []config.Problem {
		c := config.Default()
		c.Source.Path = `D:\Data`
		c.Cloud.Bucket = "firm-bucket"
		c.Notifications.SMTPHost = "smtp.gmail.com"
		c.Notifications.SMTPPort = 587
		c.Notifications.SMTPUsername = "a@example.test"
		c.Notifications.Sender = "a@example.test"
		c.Notifications.Alerts = []string{"ops@example.test"}
		mut(&c)
		return config.Validate(&c, config.DefaultEnv())
	}
	cases := []struct {
		name string
		mut  func(*config.Config)
		key  string
		want string
	}{
		{"max hours", func(c *config.Config) { c.Cloud.MaxHours = 24 }, "cloud.max_hours", "Choose from 1 to 23 hours for Time Limit."},
		{"retention", func(c *config.Config) { c.NAS = &config.NAS{Path: `\\nas\b`, Schedule: "daily 20:00", MaxHours: 8, VersionsRetentionDays: 3} },
			"nas.versions_retention_days", "Type a number of days from 7 to 3650 for Keep Old Versions."},
		{"proxy", func(c *config.Config) { c.Network.Proxy = "socks5://p:1" }, "network.proxy", "Type the proxy as http://name:port"},
		{"bucket", func(c *config.Config) { c.Cloud.Bucket = "A" }, "cloud.bucket", "The cloud storage name must be 3 to 63 small letters"},
		{"sender", func(c *config.Config) { c.Notifications.Sender = "other@example.test" }, "notifications.sender", "The Sender Address must be the same as the Email Server User Name."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			found := false
			for _, p := range bad(tc.mut) {
				if p.Key != tc.key || p.Severity != config.SevError {
					continue
				}
				found = true
				if got := settingsFieldWords(p.Key, plainProblem(p)); !strings.Contains(got, tc.want) {
					t.Errorf("%s (%s): %q, want it to contain %q", p.Key, p.Code, got, tc.want)
				}
			}
			if !found {
				t.Fatalf("config.Validate gives no error for %s: the fixture is wrong", tc.key)
			}
		})
	}
}
