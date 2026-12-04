package model

import "testing"

func TestRunListFilterEmpty(t *testing.T) {
	cases := []struct {
		name   string
		filter RunListFilter
		want   bool
	}{
		{"zero", RunListFilter{}, true},
		{"blank query", RunListFilter{Query: "  	"}, true},
		{"status", RunListFilter{Status: "completed"}, false},
		{"query", RunListFilter{Query: "alpha"}, false},
	}
	for _, tc := range cases {
		if got := tc.filter.Empty(); got != tc.want {
			t.Fatalf("%s Empty() = %v, want %v", tc.name, got, tc.want)
		}
	}
}
