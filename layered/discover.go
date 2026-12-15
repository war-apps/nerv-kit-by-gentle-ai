package layered

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/war-apps/nerv-kit-by-gentle-ai/aiworkflow"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

// LocalPath is tool's local file in the repository at root:
// "<root>/.ai-workflow/<tool>.local.yaml".
func LocalPath(root, tool string) string {
	return filepath.Join(aiworkflow.ProjectDir(root), tool+".local.yaml")
}

// Discover finds tool's three files for cwd. Outside a git repository only
// Global is set. In a linked worktree that has no local file, Local is the
// main worktree's local file when that one exists: the local file is
// untracked, so a new worktree never has one, and the user's personal
// overrides must follow them there.
func Discover(ctx context.Context, r runner.Runner, home, goos, tool, cwd string) (Paths, error) {
	p := Paths{Tool: tool, Global: filepath.Clean(aiworkflow.UserConfigPath(home, goos, tool))}
	stdout, _, code, err := r.Run(ctx, "git", "-C", cwd, "rev-parse", "--show-toplevel")
	if err != nil || code != 0 {
		return p, nil
	}
	p.Root = filepath.Clean(strings.TrimSpace(stdout))
	p.Repo = filepath.Clean(aiworkflow.ProjectConfigPath(p.Root, tool))
	p.Local = LocalPath(p.Root, tool)
	if exists(p.Local) {
		return p, nil
	}
	stdout, _, code, err = r.Run(ctx, "git", "-C", p.Root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || code != 0 {
		return p, nil
	}
	common := filepath.Clean(strings.TrimSpace(stdout))
	if filepath.Base(common) != ".git" {
		return p, nil
	}
	if main := filepath.Dir(common); main != p.Root && exists(LocalPath(main, tool)) {
		p.Local = LocalPath(main, tool)
	}
	return p, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
