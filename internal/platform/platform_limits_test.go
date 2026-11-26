package platform

import "testing"

func TestClampUint64ToInt(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	cases := []struct {
		name string
		in   uint64
		want int
	}{
		{"zero", 0, 0},
		{"small", 42, 42},
		{"max int", uint64(^uint(0) >> 1), maxInt},
		{"max int plus one", uint64(^uint(0)>>1) + 1, maxInt},
		{"uint64 max", ^uint64(0), maxInt},
	}
	for _, testCase := range cases {
		if got := clampUint64ToInt(testCase.in); got != testCase.want {
			t.Fatalf("%s: clampUint64ToInt(%d) = %d, want %d", testCase.name, testCase.in, got, testCase.want)
		}
	}
}
