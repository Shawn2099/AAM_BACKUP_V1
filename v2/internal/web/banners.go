package web

// Banners at the top of /status and of every page (17 s6.7.5). BuildBanners is pure over the settings;
// it logs at WARN only for a stored value it cannot read.

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"aam/internal/store"
)

// Banner is one banner at the top of a page (17 s6.7.5).
type Banner struct {
	Colour Colour
	Text   string
	Link   string
}

// BannerInput is the settings the banners read.
type BannerInput struct {
	Settings map[string]string
	// CertNotice is why the supplied TLS certificate is not used (CertNotice()); "" shows no banner (B13).
	CertNotice string
}

// BuildBanners builds the banners in table order: mail, clock, restore (17 s6.7.5). An unparsable
// mail_banner or clock_last shows no banner and logs one WARN for that value. log may be nil.
func BuildBanners(in BannerInput, log *slog.Logger) []Banner {
	var out []Banner
	if b, ok := mailBanner(in.Settings[store.KeyMailBanner], log); ok {
		out = append(out, b)
	}
	if b, ok := clockBanner(in.Settings[store.KeyClockLast], log); ok {
		out = append(out, b)
	}
	if file := in.Settings[store.KeyDBRestoredFrom]; file != "" {
		out = append(out, Banner{
			Colour: ColourAmber,
			Text: "AAM Backup restored the backup history from " + file + " when it started. A few recent entries can be " +
				"missing. To hide this message, open Settings, change a setting and save it. Or ask support.",
		})
	}
	if in.CertNotice != "" {
		out = append(out, Banner{Colour: ColourAmber, Text: in.CertNotice + " AAM Backup uses the built-in certificate instead."})
	}
	return out
}

// mailFixAdmin is the part of the mail banner that only the Admin can do.
const mailFixAdmin = "Ask your IT person for the correct password. For Gmail, make a new app password. Type it in Settings."

// mailBanner reads the mail_banner setting: AAM-MAIL-01 (login rejected) or AAM-MAIL-02 (send failed).
func mailBanner(raw string, log *slog.Logger) (Banner, bool) {
	if raw == "" {
		return Banner{}, false
	}
	var v struct {
		Code  string `json:"code"`
		Since string `json:"since"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		warnBanner(log, store.KeyMailBanner, err.Error())
		return Banner{}, false
	}
	switch v.Code {
	case "AAM-MAIL-01":
		return Banner{
			Colour: ColourRed,
			Text:   "Email does not work. The email server did not accept the user name or password. " + mailFixAdmin,
			Link:   "/settings#g-mail",
		}, true
	case "AAM-MAIL-02":
		return Banner{
			Colour: ColourRed,
			Text: "AAM Backup could not send email since " + humanTime(v.Since) + ". The backups still run, but nobody gets the alert " +
				"and report emails. Tell the Admin: make sure that the main server has internet. " +
				"This message goes away after AAM Backup sends an email.",
		}, true
	}
	warnBanner(log, store.KeyMailBanner, "unknown code "+v.Code)
	return Banner{}, false
}

// clockBanner reads the clock_last setting: a SKEWED result (backups paused, P188) is a red banner, OFF (5 minutes
// to 1 hour off internet time, backups go on) an amber one; OK and UNVERIFIED (no internet time, the
// clock is trusted) show nothing.
func clockBanner(raw string, log *slog.Logger) (Banner, bool) {
	if raw == "" {
		return Banner{}, false
	}
	var v struct {
		Result string `json:"result"`
		SkewS  int64  `json:"skew_s"`
	}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		warnBanner(log, store.KeyClockLast, err.Error())
		return Banner{}, false
	}
	switch v.Result {
	case "SKEWED":
		if v.SkewS == 0 {
			// Behind the last known good time, or a certificate-date error: no measured offset.
			return Banner{
				Colour: ColourRed,
				Text:   "The clock of the main server is wrong. AAM Backup does not run backups or year changes until you correct the clock.",
			}, true
		}
		return Banner{
			Colour: ColourRed,
			Text: fmt.Sprintf("The clock of the main server is wrong by about %s. AAM Backup does not run backups or year changes "+
				"until you correct the clock.", skewWords(v.SkewS)),
		}, true
	case "OFF":
		return Banner{
			Colour: ColourAmber,
			Text: fmt.Sprintf("The clock of the main server is different from internet time by about %s. AAM Backup still runs backups. "+
				"Year changes wait until you correct the clock.", skewWords(v.SkewS)),
		}, true
	case "OK", "UNVERIFIED":
		return Banner{}, false
	}
	warnBanner(log, store.KeyClockLast, "unknown result "+v.Result)
	return Banner{}, false
}

// warnBanner logs the one WARN of an unparsable banner setting.
func warnBanner(log *slog.Logger, key, why string) {
	if log == nil {
		return
	}
	log.Warn("banner setting unreadable: no banner shown", "setting", key, "reason", why)
}

// skewWords says a clock error in words: "30 seconds", "5 minutes", "15 hours", "2 days". The sign does not matter.
func skewWords(sec int64) string {
	if sec < 0 {
		sec = -sec
	}
	unit := func(n int64, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	switch {
	case sec < 90:
		return unit(sec, "second")
	case sec < 90*60:
		return unit((sec+30)/60, "minute")
	case sec < 36*3600:
		return unit((sec+1800)/3600, "hour")
	}
	return unit((sec+43200)/86400, "day")
}
