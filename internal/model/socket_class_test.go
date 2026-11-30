package model

import "testing"

func TestIsLocalSocketClass(t *testing.T) {
	for _, tc := range []struct {
		class string
		want  bool
	}{
		{"local_socket", true}, {"ws_dial_local_socket", true}, {"ws_dial_timeout", false}, {"notlocal_socket", false}, {"local_socket_other", false}, {"", false},
	} {
		if got := IsLocalSocketClass(tc.class); got != tc.want {
			t.Errorf("IsLocalSocketClass(%q) = %v, want %v", tc.class, got, tc.want)
		}
	}
}
