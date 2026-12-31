package cmd

import (
	"os"
	"strings"
	"testing"
)

// TestInteractiveYesNoPromptEOF verifies that a closed stdin (for example
// running with input redirected from /dev/null) answers the prompt with
// the default "no" instead of panicking, and tells the user why.
func TestInteractiveYesNoPromptEOF(t *testing.T) {
	// colorlog writes through fatih/color when enabled, which does not
	// follow os.Stdout being swapped, so keep output on plain fmt.
	t.Setenv("GHORG_COLOR", "disabled")

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()

	oldStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = oldStdin }()

	var answer bool
	out := captureStdout(t, func() {
		answer = interactiveYesNoPrompt("Continue?")
	})

	if answer {
		t.Fatal("EOF on stdin should default to no")
	}
	if !strings.Contains(out, "Continue? (y/N) \n") {
		t.Errorf("expected the prompt to end with a newline, got %q", out)
	}
	if !strings.Contains(out, "No input could be read from stdin") || !strings.Contains(out, "--prune-no-confirm") {
		t.Errorf("expected a message explaining the default and suggesting --prune-no-confirm, got %q", out)
	}
}
