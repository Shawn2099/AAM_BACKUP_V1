package main

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func norm(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The defaults must equal docs/gcs_lifecycle.json (P205).
func TestDefaultLifecycleEqualsDocsFile(t *testing.T) {
	want, err := os.ReadFile("../../docs/gcs_lifecycle.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := LifecycleJSON(BuildLifecycle(DefaultRetention()))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(norm(t, want), norm(t, got)) {
		t.Errorf("lifecycle differs from docs/gcs_lifecycle.json:\n%s", got)
	}
}

func TestLifecycleCustomValues(t *testing.T) {
	r := Retention{2, 3, 60, 400, 5}
	js, _ := LifecycleJSON(BuildLifecycle(r))
	var v struct{ Rule []Rule }
	if err := json.Unmarshal(js, &v); err != nil {
		t.Fatal(err)
	}
	if *v.Rule[0].Condition.DaysSinceNoncurrentTime != 2 || *v.Rule[1].Condition.NumNewerVersions != 3 ||
		*v.Rule[2].Condition.DaysSinceNoncurrentTime != 60 || *v.Rule[3].Condition.Age != 400 || *v.Rule[4].Condition.Age != 5 {
		t.Errorf("custom values not used: %s", js)
	}
}

// The cloud storage as gcloud describes it (--raw: the JSON API shape) compares equal to our rules, in any order.
func TestDescribedLifecycleComparesWithOurs(t *testing.T) {
	docs, err := os.ReadFile("../../docs/gcs_lifecycle.json")
	if err != nil {
		t.Fatal(err)
	}
	var b BucketInfo
	if err := json.Unmarshal([]byte(`{"name":"x","lifecycle":`+string(docs)+`}`), &b); err != nil {
		t.Fatal(err)
	}
	if !SameRules(b.Rules(), BuildLifecycle(DefaultRetention())) {
		t.Fatal("docs file does not compare equal")
	}
	rev := append([]Rule{}, b.Rules()...)
	rev[0], rev[4] = rev[4], rev[0]
	if !SameRules(rev, BuildLifecycle(DefaultRetention())) {
		t.Error("order should not count")
	}
	if SameRules(rev[:4], BuildLifecycle(DefaultRetention())) || SameRules(BuildLifecycle(Retention{2, 2, 92, 365, 7}), BuildLifecycle(DefaultRetention())) {
		t.Error("different rules compare equal")
	}
	if !strings.Contains(RuleText(BuildLifecycle(DefaultRetention())[0]), "SetStorageClass COLDLINE") {
		t.Error(RuleText(BuildLifecycle(DefaultRetention())[0]))
	}
}
