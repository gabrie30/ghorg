package cmd

import (
	"os"
	"testing"
)

// TestInteractiveYesNoPromptEOF verifies that a closed stdin (for example
// running with input redirected from /dev/null) answers the prompt with
// the default "no" instead of panicking.
func TestInteractiveYesNoPromptEOF(t *testing.T) {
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

	if interactiveYesNoPrompt("Continue?") {
		t.Fatal("EOF on stdin should default to no")
	}
}
