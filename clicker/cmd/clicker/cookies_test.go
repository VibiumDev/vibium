package main

import "testing"

// Setting a cookie needs a name and a value. A lone argument used to be
// swallowed: the command listed every cookie and exited 0. It must error.
func TestCookiesRejectsLoneArg(t *testing.T) {
	cmd := newCookiesCmd()

	if err := cmd.Args(cmd, []string{"session"}); err == nil {
		t.Error("a lone name argument must be rejected, not silently listed")
	}
	if err := cmd.Args(cmd, []string{}); err != nil {
		t.Errorf("no arguments (list) must be allowed, got %v", err)
	}
	if err := cmd.Args(cmd, []string{"name", "value"}); err != nil {
		t.Errorf("name and value (set) must be allowed, got %v", err)
	}
}
