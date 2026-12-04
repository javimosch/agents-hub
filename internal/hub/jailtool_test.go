package hub

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javimosch/agents-hub/internal/flow"
)

// loggingCell is cell as ahub meets it: it logs its arguments, writes the
// status file and runs nothing.
func loggingCell(t *testing.T) (path string, log func() string) {
	t.Helper()
	dir := t.TempDir()
	path, file := filepath.Join(dir, "cell"), filepath.Join(dir, "calls")
	script := `#!/bin/sh
echo "$*" >> ` + file + `
echo ran-inside
printf '{"v":1,"outcome":"exit","exit_code":0}' > "$3"
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, func() string { b, _ := os.ReadFile(file); return string(b) }
}

func TestAModelsCommandRunsInsideItsJail(t *testing.T) {
	cell, log := loggingCell(t)
	reg := toolRegistry(t, flow.ToolPolicy{Commands: []string{"echo"}, Cell: cell,
		Jails: map[string]string{"echo": "--net none"}}, "cmd")

	got, err := reg.tools["cmd"].Run(context.Background(), json.RawMessage(`{"command":"echo"}`))

	if err != nil || !strings.Contains(got, "ran-inside") || !strings.Contains(log(), "--net none") {
		t.Errorf("result=%q err=%v cell calls=%q", got, err, log())
	}
}

func TestRequiringJailsRecordsNoJobForAnUncoveredCommand(t *testing.T) {
	h, f := newTestHub(t)
	// StartJob would spawn a real supervisor if it got past the check.
	t.Setenv("HOME", t.TempDir())

	_, err := StartJob(h, flow.ToolPolicy{Commands: []string{"true"}, RequireJail: true}, Job{Command: "true"}, nil)

	if err == nil || len(f.all(RefJobs)) != 0 {
		t.Errorf("err=%v jobs=%d, want a refusal and none", err, len(f.all(RefJobs)))
	}
}
