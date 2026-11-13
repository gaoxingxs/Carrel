package hc

import (
	"context"
	"slices"
	"testing"
)

func TestCommandReachesSession(t *testing.T) {
	defer func(s string) { Session = s }(Session)
	Session = ""
	if cmd := Command(context.Background(), "hc", "ls"); cmd.Env != nil {
		t.Error("the default session changed the environment")
	}
	Session = "carrel"
	cmd := Command(context.Background(), "hc", "ls")
	if !slices.Contains(cmd.Env, "HC_SESSION=carrel") {
		t.Error("hc does not reach Carrel's session")
	}
}
