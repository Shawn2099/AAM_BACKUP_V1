package notify

import "testing"

// A raise of an open incident keeps stored variables the new event does not carry (the clock watcher's {skew}
// survives the run row that ends with the same fault).
func TestMergeVarsJSON(t *testing.T) {
	cases := []struct {
		stored string
		vars   map[string]string
		want   string
	}{
		{`{"skew":"about 2 h"}`, map[string]string{"job": "backup"}, `{"job":"backup","skew":"about 2 h"}`},
		{`{"skew":"old"}`, map[string]string{"skew": "new"}, `{"skew":"new"}`},
		{"", map[string]string{"a": "1"}, `{"a":"1"}`},
		{"null", nil, "null"},
		{"", nil, "null"},
		{`{"skew":"x"}`, nil, `{"skew":"x"}`},
		{"not json", map[string]string{"a": "1"}, `{"a":"1"}`},
	}
	for _, c := range cases {
		if got := mergeVarsJSON(c.stored, c.vars); got != c.want {
			t.Errorf("mergeVarsJSON(%q, %v) = %s, want %s", c.stored, c.vars, got, c.want)
		}
	}
}
