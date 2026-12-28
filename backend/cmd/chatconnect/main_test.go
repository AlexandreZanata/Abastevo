package main

import "testing"

func TestNoActivationWithoutExplicitSettings(t *testing.T) {
	t.Setenv("ABASTEVO_CHAT_ENABLED", "")
	if run() == nil {
		t.Fatal("unconfigured listener")
	}
}
