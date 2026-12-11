//go:build windows

package shell

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWatchScriptInterception drives the real watch.js in a Node sandbox: no
// WebView2 and no network, but the same script the window injects.
func TestWatchScriptInterception(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is needed to run the injected-script harness")
	}
	script, err := filepath.Abs("watch.js")
	if err != nil {
		t.Fatal(err)
	}
	harness, err := filepath.Abs(filepath.Join("testdata", "watch_harness.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, harness, script, "http://127.0.0.1:4567/")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("watch.js harness failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "all watch.js checks passed") {
		t.Fatalf("harness did not report success:\n%s", out)
	}
	t.Logf("%s", out)
}

// TestWatchScriptHomePlaceholder guards the one substitution Run performs.
func TestWatchScriptHomePlaceholder(t *testing.T) {
	if !strings.Contains(watch, "{{HOME}}") {
		t.Fatal("watch.js lost its home placeholder")
	}
}
