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
			Text: "The backup history was restored from " + file + " at startup. A few recent entries may be " +
				"missing. Saving Settings once hides this message.",
		})
	}
	if in.CertNotice != "" {
		out = append(out, Banner{Colour: ColourAmber, Text: in.CertNotice + " The built-in certificate is used instead."})
	}
	return out
}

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
			Text: "Mail is not working: Gmail rejected the app password. Create a new app password and paste it " +
				"in Settings.",
			Link: "/settings#mail",
		}, true
	case "AAM-MAIL-02":
		return Banner{
			Colour: ColourRed,
			Text: "Mail could not be sent since " + humanTime(v.Since) + ". Check the internet connection; the " +
				"next good mail clears this.",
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
				Text:   "The server clock is wrong. Backups and year changes are stopped until it is fixed.",
			}, true
		}
		return Banner{
			Colour: ColourRed,
			Text: fmt.Sprintf("The server clock is wrong by about %d s. Backups and year changes are stopped until "+
				"it is fixed.", v.SkewS),
		}, true
	case "OFF":
		return Banner{
			Colour: ColourAmber,
			Text: fmt.Sprintf("The server clock is off internet time by about %d s. Backups go on; year changes wait "+
				"until it is corrected.", v.SkewS),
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
