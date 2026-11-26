package runtime

import "testing"

func TestCompiledRequiresBaseURL(t *testing.T) {
	if (&Compiled{requiresBaseURL: true}).RequiresBaseURL() != true {
		t.Fatal("expected base URL requirement")
	}
	if (&Compiled{requiresBaseURL: false}).RequiresBaseURL() {
		t.Fatal("unexpected base URL requirement")
	}
}
