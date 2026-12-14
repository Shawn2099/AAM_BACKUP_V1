package main

import (
	"encoding/json"
	"errors"

	"cloud.google.com/go/storage"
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

// ToStorage converts the rules for the Google client library.
func ToStorage(rules []Rule) storage.Lifecycle {
	var out storage.Lifecycle
	for _, r := range rules {
		lr := storage.LifecycleRule{Action: storage.LifecycleAction{Type: r.Action.Type, StorageClass: r.Action.StorageClass}}
		c := r.Condition
		if c.Age != nil {
			lr.Condition.AgeInDays = int64(*c.Age)
		}
		if c.NumNewerVersions != nil {
			lr.Condition.NumNewerVersions = int64(*c.NumNewerVersions)
		}
		if c.DaysSinceNoncurrentTime != nil {
			lr.Condition.DaysSinceNoncurrentTime = int64(*c.DaysSinceNoncurrentTime)
		}
		lr.Condition.MatchesStorageClasses = c.MatchesStorageClass
		out.Rules = append(out.Rules, lr)
	}
	return out
}

// FromStorage converts back, to compare what a bucket has.
func FromStorage(l storage.Lifecycle) []Rule {
	var out []Rule
	for _, lr := range l.Rules {
		r := Rule{Action: RuleAction{lr.Action.Type, lr.Action.StorageClass}}
		c := lr.Condition
		if c.AgeInDays != 0 {
			r.Condition.Age = ip(int(c.AgeInDays))
		}
		if c.NumNewerVersions != 0 {
			r.Condition.NumNewerVersions = ip(int(c.NumNewerVersions))
		}
		if c.DaysSinceNoncurrentTime != 0 {
			r.Condition.DaysSinceNoncurrentTime = ip(int(c.DaysSinceNoncurrentTime))
		}
		r.Condition.MatchesStorageClass = c.MatchesStorageClasses
		out = append(out, r)
	}
	return out
}
