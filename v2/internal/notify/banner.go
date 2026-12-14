package notify

import (
	"context"
	"encoding/json"
	"time"

	"aam/internal/applog"
	"aam/internal/buildinfo"
	"aam/internal/mail"
	"aam/internal/store"
)

const (
	BannerCodeAuth  = "AAM-MAIL-01"
	BannerCodeOther = "AAM-MAIL-02"
)

type mailBanner struct {
	Code  string `json:"code"`
	Since string `json:"since"`
}

func (n *Notifier) updateBannerFromResult(ctx context.Context, res mail.Result) {
	if res.Outcome == mail.SENT {
		n.clearBanner(ctx)
		return
	}
	if res.Outcome == mail.NO_RECIPIENTS || res.Outcome == "" {
		return
	}
	code := BannerCodeOther
	if res.AuthRejected || res.SMTPCode == 535 || res.SMTPCode == 534 {
		code = BannerCodeAuth
	}
	n.setBanner(ctx, code)
}

func (n *Notifier) setBanner(ctx context.Context, code string) {
	if n.d.DB == nil {
		return
	}
	now := n.now()
	var setFrom string
	var changed bool
	werr := n.d.DB.Write(ctx, func(tx *store.Tx) error {
		changed = false
		raw, ok, err := tx.GetSetting(ctx, store.KeyMailBanner)
		if err != nil {
			return err
		}
		var cur mailBanner
		if ok && raw != "" {
			_ = json.Unmarshal([]byte(raw), &cur)
		}
		// MAIL-01 is never overwritten by MAIL-02.
		if cur.Code == BannerCodeAuth && code != BannerCodeAuth {
			return nil
		}
		if cur.Code == code && cur.Since != "" {
			return nil
		}
		since := cur.Since
		if since == "" {
			since = buildinfo.TS(now)
		}
		b, err := json.Marshal(mailBanner{Code: code, Since: since})
		if err != nil {
			return err
		}
		setFrom, changed = cur.Code, true
		return tx.SetSetting(ctx, store.KeyMailBanner, string(b))
	})
	if werr != nil && n.d.Log != nil {
		n.d.Log.Warn("mail banner not written", applog.KeyEvent, applog.EvMail, "code", code, "err", werr.Error())
		return
	}
	if changed && n.d.Log != nil {
		n.d.Log.Warn("mail banner set", applog.KeyEvent, applog.EvMail, "code", code, "was", setFrom)
	}
}

// MailWorks clears the mail banner after a mail that is not one of the notifier's own went out: the Send Test
// Email button of the dashboard. A banner says the last mail did not go out; a test mail that did go out says it does.
func (n *Notifier) MailWorks(ctx context.Context) { n.clearBanner(ctx) }

func (n *Notifier) clearBanner(ctx context.Context) {
	if n.d.DB == nil {
		return
	}
	var cleared bool
	_ = n.d.DB.Write(ctx, func(tx *store.Tx) error {
		raw, ok, err := tx.GetSetting(ctx, store.KeyMailBanner)
		if err != nil {
			return err
		}
		if !ok || raw == "" {
			return nil
		}
		cleared = true
		return tx.SetSetting(ctx, store.KeyMailBanner, "")
	})
	if cleared && n.d.Log != nil {
		n.d.Log.Info("banner cleared", applog.KeyEvent, applog.EvMail)
	}
}

// GetBanner returns the current mail banner code and since timestamp, if any.
func (n *Notifier) GetBanner(ctx context.Context) (code string, since time.Time, ok bool) {
	if n.d.DB == nil {
		return "", time.Time{}, false
	}
	raw, exists, err := n.d.DB.GetSetting(ctx, store.KeyMailBanner)
	if err != nil || !exists || raw == "" {
		return "", time.Time{}, false
	}
	var b mailBanner
	if err := json.Unmarshal([]byte(raw), &b); err != nil || b.Code == "" {
		return "", time.Time{}, false
	}
	t, _ := time.Parse(time.RFC3339, b.Since)
	return b.Code, t, true
}
