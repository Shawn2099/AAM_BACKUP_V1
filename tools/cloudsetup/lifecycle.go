package main

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
)

// Retention holds the bucket policy numbers (P205). The defaults equal
// docs/gcs_lifecycle.json.
type Retention struct {
	ColdlineAfterNoncurrentDays int // old versions to COLDLINE after N days
	KeepNewerVersions           int // delete a version when N newer versions exist
	DeleteNoncurrentAfterDays   int // delete old versions N days after they stopped being current
	ArchiveAfterAgeDays         int // ARCHIVE after N days of age
	AbortUploadsAfterDays       int // abort unfinished uploads after N days
}

func DefaultRetention() Retention {
	return Retention{1, 2, 92, 365, 7}
}

func (r Retention) Validate() error {
	checks := []struct {
		n    string
		v, m int
	}{
		{"Days before old versions go to Coldline", r.ColdlineAfterNoncurrentDays, 1},
		{"Newer versions to keep", r.KeepNewerVersions, 1},
		{"Days before old versions are deleted", r.DeleteNoncurrentAfterDays, 1},
		{"Days before objects go to Archive", r.ArchiveAfterAgeDays, 1},
		{"Days before unfinished uploads stop", r.AbortUploadsAfterDays, 1},
	}
	for _, c := range checks {
		if err := ValidateDays(c.n, c.v, c.m); err != nil {
			return err
		}
	}
	if r.DeleteNoncurrentAfterDays <= r.ColdlineAfterNoncurrentDays {
		return errors.New("Old versions must be deleted later than they go to Coldline.")
	}
	return nil
}

// Rule is a lifecycle rule in the JSON shape of docs/gcs_lifecycle.json.
type Rule struct {
	Action    RuleAction    `json:"action"`
	Condition RuleCondition `json:"condition"`
}
type RuleAction struct {
	Type         string `json:"type"`
	StorageClass string `json:"storageClass,omitempty"`
}
type RuleCondition struct {
	Age                     *int     `json:"age,omitempty"`
	NumNewerVersions        *int     `json:"numNewerVersions,omitempty"`
	DaysSinceNoncurrentTime *int     `json:"daysSinceNoncurrentTime,omitempty"`
	MatchesStorageClass     []string `json:"matchesStorageClass,omitempty"`
}

func ip(n int) *int { return &n }

// BuildLifecycle builds the five rules of P205 in the order of the JSON file.
func BuildLifecycle(r Retention) []Rule {
	return []Rule{
		{RuleAction{"SetStorageClass", "COLDLINE"}, RuleCondition{DaysSinceNoncurrentTime: ip(r.ColdlineAfterNoncurrentDays), MatchesStorageClass: []string{"STANDARD"}}},
		{RuleAction{Type: "Delete"}, RuleCondition{NumNewerVersions: ip(r.KeepNewerVersions)}},
		{RuleAction{Type: "Delete"}, RuleCondition{DaysSinceNoncurrentTime: ip(r.DeleteNoncurrentAfterDays)}},
		{RuleAction{"SetStorageClass", "ARCHIVE"}, RuleCondition{Age: ip(r.ArchiveAfterAgeDays)}},
		{RuleAction{Type: "AbortIncompleteMultipartUpload"}, RuleCondition{Age: ip(r.AbortUploadsAfterDays)}},
	}
}

// LifecycleJSON renders the rules like docs/gcs_lifecycle.json.
func LifecycleJSON(rules []Rule) ([]byte, error) {
	return json.MarshalIndent(map[string]any{"rule": rules}, "", "  ")
}

// SameRules says whether a cloud storage has exactly these rules (the order counts not).
func SameRules(have, want []Rule) bool {
	if len(have) != len(want) {
		return false
	}
	used := make([]bool, len(have))
	for _, w := range want {
		found := false
		for i, h := range have {
			if !used[i] && reflect.DeepEqual(normRule(h), normRule(w)) {
				used[i], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func normRule(r Rule) Rule {
	if len(r.Condition.MatchesStorageClass) == 0 {
		r.Condition.MatchesStorageClass = nil
	}
	return r
}

// RuleText says one rule in plain words.
func RuleText(r Rule) string {
	c := r.Condition
	var cond []string
	if c.Age != nil {
		cond = append(cond, "age "+itoa(*c.Age)+" days")
	}
	if c.NumNewerVersions != nil {
		cond = append(cond, itoa(*c.NumNewerVersions)+" newer versions")
	}
	if c.DaysSinceNoncurrentTime != nil {
		cond = append(cond, itoa(*c.DaysSinceNoncurrentTime)+" days old version")
	}
	if len(c.MatchesStorageClass) > 0 {
		cond = append(cond, "class "+join(c.MatchesStorageClass))
	}
	a := r.Action.Type
	if r.Action.StorageClass != "" {
		a += " " + r.Action.StorageClass
	}
	return a + " (" + join(cond) + ")"
}

func itoa(n int) string { return strconv.Itoa(n) }

func join(s []string) string { return strings.Join(s, ", ") }
