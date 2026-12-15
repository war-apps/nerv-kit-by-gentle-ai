package layered_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner/runnertest"
)

var saveNow = time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

// checkIgnore scripts "git check-ignore" for root with exit code.
func checkIgnore(root string, code int) *runnertest.FakeRunner {
	return &runnertest.FakeRunner{Responses: map[string]runnertest.Response{
		"git -C " + root + " check-ignore -q .ai-workflow/x.local.yaml": {ExitCode: code},
	}}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEnsureIgnored_AlreadyIgnored(t *testing.T) {
	root := t.TempDir()
	changed, err := layered.EnsureIgnored(context.Background(), checkIgnore(root, 0), root)
	if err != nil || changed {
		t.Errorf("changed %v, err %v", changed, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".gitignore")); !errors.Is(err, os.ErrNotExist) {
		t.Error(".gitignore was created")
	}
}

func TestEnsureIgnored_AppendsOnItsOwnLine(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, err := layered.EnsureIgnored(context.Background(), checkIgnore(root, 1), root)
	if err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	if got := read(t, filepath.Join(root, ".gitignore")); got != "bin\n.ai-workflow/*.local.yaml*\n" {
		t.Errorf(".gitignore = %q", got)
	}
}

func TestEnsureIgnored_CreatesFile(t *testing.T) {
	root := t.TempDir()
	if _, err := layered.EnsureIgnored(context.Background(), checkIgnore(root, 1), root); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(root, ".gitignore")); got != ".ai-workflow/*.local.yaml*\n" {
		t.Errorf(".gitignore = %q", got)
	}
}

func TestEnsureIgnored_GitFailureIsAnError(t *testing.T) {
	root := t.TempDir()
	if _, err := layered.EnsureIgnored(context.Background(), checkIgnore(root, 128), root); err == nil {
		t.Error("want an error for exit 128")
	}
}

func save(w *world, r *runnertest.FakeRunner, scope layered.Layer, key, value string, rules layered.Rules) (bool, error) {
	return layered.Save(context.Background(), r, w.paths, scope, key, value, rules, saveNow)
}

func TestSave_GlobalCreatesFileWith0600(t *testing.T) {
	w := newWorld(t)
	written, err := save(w, &runnertest.FakeRunner{}, layered.Global, "git.base_branch", "main", layered.Rules{})
	if err != nil || !written {
		t.Fatalf("written %v, err %v", written, err)
	}
	if got := read(t, w.paths.Global); got != "git:\n  base_branch: main\n" {
		t.Errorf("global = %q", got)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(w.paths.Global); info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v", info.Mode().Perm())
		}
	}
}

func TestSave_RepoRefusesPersonalKey(t *testing.T) {
	w := newWorld(t)
	_, err := save(w, &runnertest.FakeRunner{}, layered.Repo, sshKey, "k", layered.Rules{Personal: matches(sshKey)})
	if !errors.Is(err, layered.ErrPersonalInRepo) || err.Error() != sshKey+" is personal: save it with --scope local or --scope global" {
		t.Errorf("err = %v", err)
	}
	if _, statErr := os.Stat(w.paths.Repo); !errors.Is(statErr, os.ErrNotExist) {
		t.Error("the repository file was created")
	}
}

func TestSave_LocalEnsuresIgnoreThenWrites(t *testing.T) {
	w := newWorld(t)
	r := checkIgnore(w.paths.Root, 1)
	if _, err := save(w, r, layered.Local, sshKey, "k", layered.Rules{Personal: matches(sshKey)}); err != nil {
		t.Fatal(err)
	}
	if len(r.Calls) != 2 || r.Calls[0].Args[2] != "check-ignore" {
		t.Errorf("git calls = %+v", r.Calls)
	}
	if got := read(t, filepath.Join(w.paths.Root, ".gitignore")); got != ".ai-workflow/*.local.yaml*\n" {
		t.Errorf(".gitignore = %q", got)
	}
	if got := read(t, w.paths.Local); got != "deploy:\n  providers:\n    ssh-compose:\n      ssh_key: k\n" {
		t.Errorf("local = %q", got)
	}
}

func TestSave_LocalWritesTheDiscoveredMainFile(t *testing.T) {
	w := newWorld(t)
	main := filepath.Join(filepath.Dir(w.paths.Root), "main", ".ai-workflow", "release.local.yaml")
	w.write(main, "a: 1\n")
	w.paths.Local = main
	if _, err := save(w, checkIgnore(w.paths.Root, 0), layered.Local, "a", "2", layered.Rules{}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, main); got != "a: 2\n" {
		t.Errorf("main local = %q", got)
	}
}

func TestSave_OutsideRepository(t *testing.T) {
	w := newWorld(t)
	w.paths.Root, w.paths.Repo, w.paths.Local = "", "", ""
	for _, scope := range []layered.Layer{layered.Repo, layered.Local} {
		if _, err := save(w, &runnertest.FakeRunner{}, scope, "a", "1", layered.Rules{}); !errors.Is(err, layered.ErrNoRepository) {
			t.Errorf("%s: err = %v", scope, err)
		}
	}
}

func TestSave_UnchangedIsNoWrite(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "a: 1\n")
	written, err := save(w, &runnertest.FakeRunner{}, layered.Repo, "a", "1", layered.Rules{})
	if err != nil || written {
		t.Errorf("written %v, err %v", written, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(w.paths.Repo))
	if len(entries) != 1 {
		t.Errorf("files = %v, want only release.yaml (no backup)", entries)
	}
}

func TestSave_ExistingFileKeepsCommentsAndBacksUp(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "# mine\na: 1\nb: 2\n")
	if _, err := save(w, &runnertest.FakeRunner{}, layered.Repo, "a", "3", layered.Rules{}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, w.paths.Repo); got != "# mine\na: 3\nb: 2\n" {
		t.Errorf("repo = %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(w.paths.Repo))
	if len(entries) != 2 {
		t.Errorf("files = %v, want the file and one backup", entries)
	}
}

// The local file holds personal keys: like the global file, mode 0600.
func TestSave_LocalIs0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no POSIX modes")
	}
	w := newWorld(t)
	if _, err := save(w, checkIgnore(w.paths.Root, 0), layered.Local, "a", "1", layered.Rules{}); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(w.paths.Local); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v", info.Mode().Perm())
	}
}

// Backups of the local file hold personal values too: the ignore rule must
// cover them, so a .gitignore with only the old line is extended.
func TestEnsureIgnored_CoversLocalBackups(t *testing.T) {
	root := t.TempDir()
	r := &runnertest.FakeRunner{Responses: map[string]runnertest.Response{
		"git -C " + root + " check-ignore -q .ai-workflow/x.local.yaml":                             {ExitCode: 0},
		"git -C " + root + " check-ignore -q .ai-workflow/x.local.yaml.bak-configure-20261215-1000": {ExitCode: 1},
	}}
	changed, err := layered.EnsureIgnored(context.Background(), r, root)
	if err != nil || !changed {
		t.Fatalf("changed %v, err %v", changed, err)
	}
	if got := read(t, filepath.Join(root, ".gitignore")); got != ".ai-workflow/*.local.yaml*\n" {
		t.Errorf(".gitignore = %q", got)
	}
}

// A key under a personal mapping is personal too.
func TestSave_RepoRefusesAKeyUnderAPersonalMapping(t *testing.T) {
	w := newWorld(t)
	_, err := save(w, &runnertest.FakeRunner{}, layered.Repo, "identity.email", "e", layered.Rules{Personal: matches("identity")})
	if !errors.Is(err, layered.ErrPersonalInRepo) {
		t.Errorf("err = %v", err)
	}
}
