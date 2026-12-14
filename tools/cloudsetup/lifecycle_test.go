package main

import (
	"encoding/json"
	"os"
	"reflect"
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

func TestStorageRoundTrip(t *testing.T) {
	rules := BuildLifecycle(DefaultRetention())
	if !reflect.DeepEqual(rules, FromStorage(ToStorage(rules))) {
		t.Error("round trip through the storage type changed the rules")
	}
	s := ToStorage(rules)
	if s.Rules[4].Action.Type != "AbortIncompleteMultipartUpload" || s.Rules[4].Condition.AgeInDays != 7 {
		t.Error("abort rule wrong")
	}
}
