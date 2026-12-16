package layered

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

// A failed local write restores the repository file and removes the local
// file the migration created.
func TestMovePersonal_RollbackOnFailure(t *testing.T) {
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	p := Paths{Tool: "task", Root: root, Global: filepath.Join(t.TempDir(), "task.yaml"),
		Repo: filepath.Join(root, ".ai-workflow", "task.yaml"), Local: LocalPath(root, "task")}
	before := "provider: teamwork\ntimer_store: shared\n"
	if err := os.MkdirAll(filepath.Dir(p.Repo), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Repo, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}

	real := saveLocal
	saveLocal = func(string, []byte, time.Time) (string, error) { return "", errors.New("disk full") }
	t.Cleanup(func() { saveLocal = real })

	rules := Rules{Personal: func(path string) bool { return path == "timer_store" }}
	yes := func(string, string) (bool, error) { return true, nil }
	if _, err := MovePersonal(context.Background(), runner.ExecRunner{}, p, rules, time.Now(), false, yes); err == nil {
		t.Fatal("no error")
	}
	if got, _ := os.ReadFile(p.Repo); string(got) != before {
		t.Errorf("repository file not restored: %q", got)
	}
	if _, err := os.Stat(p.Local); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("local file left behind: %v", err)
	}
}
