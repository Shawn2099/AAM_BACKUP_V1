package mail

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/textproto"
	"strings"
	"syscall"
	"unicode/utf8"
)

type errKind int

const (
	kindTemporary errKind = iota
	kindPermanent
)

type classified struct {
	kind         errKind
	code         int
	authRejected bool
	quota        bool
}

func classifyErr(err error, sendCode int, enhanced string) classified {
	if err == nil {
		return classified{}
	}
	if errors.Is(err, context.Canceled) {
		return classified{kind: kindTemporary}
	}

	code := sendCode
	if code == 0 {
		var tpErr *textproto.Error
		if errors.As(err, &tpErr) {
			code = tpErr.Code
		}
	}

	if code == 535 || code == 534 {
		return classified{kind: kindPermanent, code: code, authRejected: true}
	}
	if code >= 500 && code <= 599 {
		return classified{
			kind:  kindPermanent,
			code:  code,
			quota: isQuotaRefusal(code, enhanced, err.Error()),
		}
	}
	if code >= 400 && code <= 499 {
		return classified{kind: kindTemporary, code: code}
	}

	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certInvalid x509.CertificateInvalidError
	if errors.As(err, &unknownAuth) || errors.As(err, &hostErr) || errors.As(err, &certInvalid) {
		return classified{kind: kindPermanent, code: code}
	}

	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "starttls") && (strings.Contains(msg, "not support") || strings.Contains(msg, "mandatory") || strings.Contains(msg, "not offered")) {
		return classified{kind: kindPermanent, code: code}
	}
	if strings.Contains(msg, "x509:") || strings.Contains(msg, "certificate") {
		return classified{kind: kindPermanent, code: code}
	}

	var netErr net.Error
	if errors.As(err, &netErr) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, context.DeadlineExceeded) {
		return classified{kind: kindTemporary, code: code}
	}

	return classified{kind: kindTemporary, code: code}
}

func isQuotaRefusal(code int, enhanced, errText string) bool {
	if code != 550 && code != 552 && code != 554 {
		return false
	}
	if enhanced == "5.4.5" || strings.Contains(errText, "5.4.5") {
		return true
	}
	lower := strings.ToLower(errText)
	return strings.Contains(lower, "quota") ||
		strings.Contains(lower, "limit exceeded") ||
		strings.Contains(lower, "too many")
}

func sanitizeErr(err error, password string) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if password != "" {
		s = strings.ReplaceAll(s, password, "<redacted>")
	}
	if len(s) > 300 {
		cut := 300
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
	}
	return s
}
