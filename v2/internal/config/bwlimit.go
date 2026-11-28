package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var bwRateRe = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[KMGkmg]?$`)

// CheckBWLimit validates an rclone --bwlimit value (empty, "off", rate, or strictly increasing HH:MM,rate timetable).
func CheckBWLimit(s string) error {
	if s == "" || s == "off" {
		return nil
	}
	if !strings.Contains(s, " ") && !strings.Contains(s, ",") {
		if !bwRateRe.MatchString(s) {
			return fmt.Errorf("invalid bwlimit rate %q", s)
		}
		return nil
	}

	parts := strings.Split(s, " ")
	prevMin := -1
	for _, entry := range parts {
		if entry == "" {
			return fmt.Errorf("invalid bwlimit timetable %q: empty entry (extra space)", s)
		}
		kv := strings.Split(entry, ",")
		if len(kv) != 2 {
			return fmt.Errorf("invalid bwlimit timetable entry %q", entry)
		}
		hhmm, rate := kv[0], kv[1]
		if len(hhmm) != 5 || hhmm[2] != ':' {
			return fmt.Errorf("invalid bwlimit time %q in entry %q (expected HH:MM)", hhmm, entry)
		}
		hh, errH := strconv.Atoi(hhmm[:2])
		mm, errM := strconv.Atoi(hhmm[3:])
		if errH != nil || errM != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
			return fmt.Errorf("invalid bwlimit time %q in entry %q", hhmm, entry)
		}
		totalMin := hh*60 + mm
		if totalMin <= prevMin {
			return fmt.Errorf("bwlimit timetable times must be strictly increasing (at %q)", entry)
		}
		prevMin = totalMin

		if rate != "off" && !bwRateRe.MatchString(rate) {
			return fmt.Errorf("invalid bwlimit rate %q in entry %q", rate, entry)
		}
	}
	return nil
}
