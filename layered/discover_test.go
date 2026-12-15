package layered_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner/runnertest"
)

func toplevel(cwd, root string) map[string]runnertest.Response {
	return map[string]runnertest.Response{"git -C " + cwd + " rev-parse --show-toplevel": {Stdout: root + "\n"}}
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func commonDirCalls(r *runnertest.FakeRunner) int {
	n := 0
	for _, c := range r.Calls {
		if strings.Contains(strings.Join(c.Args, " "), "--git-common-dir") {
			n++
		}
	}
	return n
}

func TestDiscover_OutsideRepo(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	r := &runnertest.FakeRunner{Default: runnertest.Response{ExitCode: 128}}
	p, err := layered.Discover(context.Background(), r, home, runtime.GOOS, "task", cwd)
	if err != nil {
		t.Fatal(err)
	}
	if p.Global != aiworkflow.UserConfigPath(home, runtime.GOOS, "task") || p.Root != "" || p.Repo != "" || p.Local != "" || p.Tool != "task" {
		t.Errorf("paths = %+v", p)
	}
}

func TestDiscover_InRepo(t *testing.T) {
	root := t.TempDir()
	touch(t, layered.LocalPath(root, "task"))
	r := &runnertest.FakeRunner{Responses: toplevel(root, root)}
	p, err := layered.Discover(context.Background(), r, t.TempDir(), runtime.GOOS, "task", root)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != root || p.Repo != aiworkflow.ProjectConfigPath(root, "task") || p.Local != filepath.Join(root, ".ai-workflow", "task.local.yaml") {
		t.Errorf("paths = %+v", p)
	}
	if n := commonDirCalls(r); n != 0 {
		t.Errorf("--git-common-dir called %d times with a local file present", n)
	}
}

func worktreeWorld(t *testing.T) (main, wt string, r *runnertest.FakeRunner) {
	dir := t.TempDir()
	main, wt = filepath.Join(dir, "main"), filepath.Join(dir, "wt")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	resp := toplevel(wt, wt)
	resp["git -C "+wt+" rev-parse --path-format=absolute --git-common-dir"] = runnertest.Response{Stdout: filepath.Join(main, ".git") + "\n"}
	return main, wt, &runnertest.FakeRunner{Responses: resp}
}

func TestDiscover_WorktreeFallsBackToMainLocal(t *testing.T) {
	main, wt, r := worktreeWorld(t)
	touch(t, layered.LocalPath(main, "release"))
	p, err := layered.Discover(context.Background(), r, t.TempDir(), runtime.GOOS, "release", wt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Root != wt || p.Local != layered.LocalPath(main, "release") {
		t.Errorf("paths = %+v", p)
	}
}

func TestDiscover_WorktreeWithoutAnyLocal(t *testing.T) {
	_, wt, r := worktreeWorld(t)
	p, err := layered.Discover(context.Background(), r, t.TempDir(), runtime.GOOS, "release", wt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Local != layered.LocalPath(wt, "release") {
		t.Errorf("Local = %s", p.Local)
	}
}
