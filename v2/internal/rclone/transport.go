package rclone

import (
	"regexp"
	"strings"
)

// Fault describes a classified transport-level error from rclone output.
type Fault struct {
	Code      string
	Retryable bool
	Class     string
	Phrase    string
}

type faultRule struct {
	class     string
	code      string
	retryable bool
	patterns  []*regexp.Regexp
	phrases   []string
	requireEmptyObject bool
}

var (
	exclDiffRe    = regexp.MustCompile(`(?i)\b[a-z0-9-]+ differ\s*$`)
	exclNotInRe   = regexp.MustCompile(`(?i)^file not in `)
	summaryNumRe  = regexp.MustCompile(`(?i)\b\d+\s+(differences found|errors while checking|errors)\b`)
)

func compilePatterns(pats ...string) ([]*regexp.Regexp, []string) {
	res := make([]*regexp.Regexp, len(pats))
	for i, p := range pats {
		res[i] = regexp.MustCompile("(?i)" + p)
	}
	return res, pats
}

func makeRule(class, code string, retryable bool, pats ...string) faultRule {
	res, phrases := compilePatterns(pats...)
	return faultRule{class: class, code: code, retryable: retryable, patterns: res, phrases: phrases}
}

var gcsRules = []faultRule{
	makeRule("tls", "AAM-CLD-02", true, `x509:`, `certificate signed by unknown authority`, `failed to verify certificate`, `self[- ]signed certificate`, `tls: failed to verify`),
	makeRule("dns", "AAM-CLD-01", true, `no such host`, `getaddrinfo`, `name resolution`, `dial tcp: lookup`, `server misbehaving`),
	makeRule("network", "AAM-CLD-01", true, `dial tcp`, `connectex`, `connection refused`, `connection reset`, `forcibly closed`, `i/o timeout`, `timed out`, `timeout awaiting response headers`, `tls handshake timeout`, `context deadline exceeded`, `network is unreachable`, `no route to host`, `broken pipe`, `unexpected eof`, `wsarecv`, `wsasend`, `server sent goaway`, `googleapi: error 5\d\d`, `cannot fetch token: 5\d\d`, `backenderror`, `internal error`, `service unavailable`),
	makeRule("ratelimit", "AAM-CLD-01", true, `ratelimitexceeded`, `userratelimitexceeded`, `googleapi: error 429`, `too many requests`),
	makeRule("key", "AAM-CLD-04", false, `could not parse json key`, `failed to parse credentials`, `error processing credentials`, `private key should be a pem`, `didn't find section in config file`),
	makeRule("auth", "AAM-CLD-03", false, `oauth2: cannot fetch token`, `invalid_grant`, `invalid_client`, `unauthorized_client`, `googleapi: error 401`, `invalid jwt`, `\b401 unauthori[sz]ed`),
	makeRule("quota", "AAM-CLD-07", false, `billing`, `accountdisabled`, `account disabled`, `quotaexceeded`, `quota exceeded`, `usersuspended`, `project .* (closed|disabled)`),
	// rclone v1.76.0 prints "error listing: directory not found" (exit 3) for a missing GCS bucket;
	// the GCS backend maps a bucket-level 404 on listing to fs.ErrorDirNotFound.
	makeRule("bucket", "AAM-CLD-06", false, `bucket does not exist`, `bucket not found`, `notfound: bucket`, `the specified bucket does not exist`, `directory not found`),
	makeRule("permission", "AAM-CLD-05", false, `googleapi: error 403`, `\b403 forbidden`, `forbidden`, `does not have storage\.`, `permission denied`, `accessdenied`, `access denied`, `insufficient permission`),
	makeRule("listing", "", false, `error listing`, `couldn't list`, `failed to list`),
}

var smbRules = []faultRule{
	makeRule("disk_full", "AAM-DST-11", false, `there is not enough space on the disk`, `not enough space`, `disk full`, `the disk is full`, `no space left on device`),
	makeRule("smb_host", "AAM-NAS-01", true, `the network path was not found`, `the network location cannot be reached`, `the remote computer is not available`, `no such host`, `dial tcp`, `connectex`, `i/o timeout`, `network is unreachable`, `no route to host`, `winerror 53`, `winerror 1231`),
	makeRule("smb_share", "AAM-NAS-07", true, `the specified network name is no longer available`, `the network name cannot be found`, `an unexpected network error occurred`, `the semaphore timeout period has expired`, `the specified server cannot perform the requested operation`, `connection reset`, `winerror 64`, `winerror 67`, `winerror 59`, `winerror 121`),
	makeRule("smb_auth", "AAM-NAS-03", false, `the user name or password is incorrect`, `logon failure`, `the specified network password is not correct`, `account is disabled`, `password has expired`),
	{
		class:              "smb_auth",
		code:               "AAM-NAS-03",
		retryable:          false,
		patterns:           []*regexp.Regexp{regexp.MustCompile(`(?i)access is denied`)},
		phrases:            []string{`access is denied`},
		requireEmptyObject: true,
	},
	makeRule("listing", "", false, `error listing`, `couldn't list`, `failed to list`),
}

// TransportFault scans error lines and stderr lines for a matching transport fault.
func TransportFault(k Kind, lines []LogLine, stderr []string) Fault {
	all := make([]LogLine, 0, len(lines)+len(stderr))
	all = append(all, lines...)
	for _, s := range stderr {
		all = append(all, LogLine{Level: "error", Msg: s})
	}

	type candidate struct {
		msg    string
		object string
	}
	var cands []candidate
	for _, l := range all {
		if isLockedLine(l) {
			continue
		}
		low := strings.ToLower(l.Msg)
		if strings.Contains(low, "failed to open source object") {
			continue
		}
		if exclDiffRe.MatchString(l.Msg) || exclNotInRe.MatchString(l.Msg) {
			continue
		}
		masked := summaryNumRe.ReplaceAllString(l.Msg, "N $1")
		cands = append(cands, candidate{msg: masked, object: l.Object})
	}

	rules := gcsRules
	if k == KindSMB {
		rules = smbRules
	}
	for _, rule := range rules {
		for _, c := range cands {
			if rule.requireEmptyObject && c.object != "" {
				continue
			}
			for i, re := range rule.patterns {
				if re.MatchString(c.msg) {
					return Fault{
						Code:      rule.code,
						Retryable: rule.retryable,
						Class:     rule.class,
						Phrase:    rule.phrases[i],
					}
				}
			}
		}
	}
	return Fault{}
}
