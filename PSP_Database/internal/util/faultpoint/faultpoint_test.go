package faultpoint

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Hit can kill the process, so we can't call it with a matching name inside
// the normal test run. Instead the test starts a second copy of this test
// binary (the "child") with TRAFIK_CRASH_AT=x set, and watches what happens.

func TestCrashesAtTheNamedPoint(t *testing.T) {
	dir := t.TempDir()

	cmd := exec.Command(os.Args[0], "-test.run=^TestChildProcess$")
	cmd.Env = append(os.Environ(), "TRAFIK_CRASH_AT=x", "FAULTPOINT_CHILD_DIR="+dir)
	err := cmd.Run()

	// The child should die with exit code 137, like a killed process.
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok || exitErr.ExitCode() != 137 {
		t.Fatalf("child should exit with 137, got: %v", err)
	}

	// Hit("y") is not the chosen point, so the child carried on past it...
	if _, err := os.Stat(filepath.Join(dir, "passed-y")); err != nil {
		t.Error("the child stopped at Hit(\"y\"), but only \"x\" should stop it")
	}
	// ...but nothing after Hit("x") ran, not even a deferred function.
	if _, err := os.Stat(filepath.Join(dir, "passed-x")); err == nil {
		t.Error("the child kept going after Hit(\"x\")")
	}
	if _, err := os.Stat(filepath.Join(dir, "deferred")); err == nil {
		t.Error("a deferred function ran; a crash shouldn't run them")
	}
}

// TestChildProcess only does something when started by the test above.
func TestChildProcess(t *testing.T) {
	dir := os.Getenv("FAULTPOINT_CHILD_DIR")
	if dir == "" {
		t.Skip("only runs as the child of TestCrashesAtTheNamedPoint")
	}
	touch := func(name string) { os.WriteFile(filepath.Join(dir, name), nil, 0o644) }

	defer touch("deferred")
	Hit("y")
	touch("passed-y")
	Hit("x")
	touch("passed-x")
}

// With TRAFIK_CRASH_AT unset (a normal run), Hit does nothing.
func TestDoesNothingWhenOff(t *testing.T) {
	if os.Getenv("TRAFIK_CRASH_AT") != "" {
		t.Skip("TRAFIK_CRASH_AT is set in this environment")
	}
	Hit("x")
	Hit("anything")
}
