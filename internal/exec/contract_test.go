package exec

import (
	"context"
	"testing"
)

func TestWithGroup(t *testing.T) {
	ctx := context.Background()
	if Group(ctx) != "" {
		t.Fatal("empty context has a group")
	}
	if got := WithGroup(ctx, ""); got != ctx {
		t.Fatal("empty group changed the context")
	}
	grouped := WithGroup(ctx, "checkout")
	if Group(grouped) != "checkout" {
		t.Fatalf("group = %q", Group(grouped))
	}
	if Group(context.WithValue(ctx, "other", "v")) != "" {
		t.Fatal("unrelated context value read as group")
	}
}
