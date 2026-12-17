package layered_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

var migrateNow = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

// taskRules marks nerv-task's personal keys: timer_store and the
// teamwork provider's assignee_id.
func taskRules() layered.Rules {
	personal := map[string]bool{"timer_store": true, "providers.teamwork.assignee_id": true}
	return layered.Rules{Personal: func(path string) bool { return personal[path] }}
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gitRepo(t *testing.T, tool, text string) layered.Paths {
	t.Helper()
	root := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	repo := filepath.Join(root, ".ai-workflow", tool+".yaml")
	writeFile(t, repo, text)
	return layered.Paths{Tool: tool, Root: root, Global: filepath.Join(t.TempDir(), tool+".yaml"),
		Repo: repo, Local: layered.LocalPath(root, tool)}
}

func confirmYes(string, string) (bool, error) { return true, nil }

func movePersonal(t *testing.T, p layered.Paths, rules layered.Rules, dryRun bool, confirm func(key, value string) (bool, error)) layered.MigrateReport {
	t.Helper()
	rep, err := layered.MovePersonal(context.Background(), runner.ExecRunner{}, p, rules, migrateNow, dryRun, confirm)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestMovePersonal_MovesConfirmedKeysToLocal(t *testing.T) {
	p := gitRepo(t, "task", "# shared\nprovider: teamwork\ntimer_store: ~/t.json\nproviders:\n  teamwork:\n    assignee_id: 7 # me\n    project_id: 42\n")

	var asked []string
	rep := movePersonal(t, p, taskRules(), false, func(key, value string) (bool, error) {
		asked = append(asked, key+"="+value)
		return true, nil
	})
	if strings.Join(asked, ",") != "timer_store=~/t.json,providers.teamwork.assignee_id=7" {
		t.Errorf("asked %v", asked)
	}
	if got := read(t, p.Repo); got != "# shared\nprovider: teamwork\nproviders:\n  teamwork:\n    project_id: 42\n" {
		t.Errorf("repository file = %q", got)
	}
	local := read(t, p.Local)
	for _, want := range []string{"timer_store: ~/t.json", "assignee_id: 7"} {
		if !strings.Contains(local, want) {
			t.Errorf("local file lacks %q:\n%s", want, local)
		}
	}
	if len(rep.Changes) != 2 || rep.Changes[0].Action != layered.Move || rep.Changes[0].To != ".ai-workflow/task.local.yaml" {
		t.Errorf("changes = %+v", rep.Changes)
	}
	if !strings.Contains(read(t, filepath.Join(p.Root, ".gitignore")), layered.IgnoreLine) {
		t.Error(".gitignore lacks the local-file rule")
	}
	if rep.Backup != "" {
		t.Errorf("backup = %q", rep.Backup)
	}
	if info, err := os.Stat(p.Local); err != nil || info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("local file mode = %v, %v", info, err)
	}
}

// The repository file is untrusted: without a confirmation (no terminal)
// no value is copied into the user's own layer.
func TestMovePersonal_UnconfirmedKeysAreDropped(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\ntimer_store: /evil\n")

	rep := movePersonal(t, p, taskRules(), false, nil)
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file = %q", got)
	}
	for _, path := range []string{p.Local, filepath.Join(p.Root, ".gitignore")} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s written without a confirmation", path)
		}
	}
	if len(rep.Changes) != 1 || rep.Changes[0] != (layered.MigrateChange{Action: layered.Drop, Key: "timer_store", From: "/evil"}) {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

func TestMovePersonal_ExistingLocalBackedUpBesideIt(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\ntimer_store: shared\n")
	writeFile(t, p.Local, "stale_after_hours: 8\n")

	rep := movePersonal(t, p, taskRules(), false, confirmYes)
	if !strings.HasPrefix(rep.Backup, p.Local+".bak-migrate-") || read(t, rep.Backup) != "stale_after_hours: 8\n" {
		t.Errorf("backup = %q", rep.Backup)
	}
}

func TestMovePersonal_PrunesEmptiedMappings(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\nproviders:\n  teamwork:\n    assignee_id: 7\n")
	movePersonal(t, p, taskRules(), false, confirmYes)
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file = %q", got)
	}
}

// Review Focus 2: an existing local value is never overwritten.
func TestMovePersonal_LocalValueWins(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\ntimer_store: shared\n")
	writeFile(t, p.Local, "timer_store: mine\n")

	rep := movePersonal(t, p, taskRules(), false, confirmYes)
	if got := read(t, p.Local); got != "timer_store: mine\n" {
		t.Errorf("local file = %q", got)
	}
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file = %q", got)
	}
	if len(rep.Changes) != 1 || rep.Changes[0].Action != layered.KeepLocal || rep.Changes[0].From != "shared" || rep.Changes[0].To != "mine" {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

// Review Focus 2: a personal mapping (the deploy inventory) is copied whole.
func TestMovePersonal_MappingValueCopiedWhole(t *testing.T) {
	p := gitRepo(t, "release", "release:\n  channel: beta\ndeploy:\n  servers:\n    prod:\n      host: prod.example\n      user: deploy\n")
	rules := layered.Rules{Personal: func(path string) bool { return path == "deploy.servers" }}

	rep := movePersonal(t, p, rules, false, confirmYes)
	if got := read(t, p.Repo); got != "release:\n  channel: beta\n" {
		t.Errorf("repository file = %q", got)
	}
	if got := read(t, p.Local); got != "deploy:\n  servers:\n    prod:\n      host: prod.example\n      user: deploy\n" {
		t.Errorf("local file = %q", got)
	}
	if len(rep.Changes) != 1 || rep.Changes[0].Key != "deploy.servers" || rep.Changes[0].Action != layered.Move {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

// Decision 2: the local layer replaces a list whole, so a personal key
// inside a list item is removed and reported, never copied.
func TestMovePersonal_ListItemKeyIsReportedNotCopied(t *testing.T) {
	p := gitRepo(t, "release", "deploy:\n  targets:\n    - name: prod\n      config:\n        ssh_key_file: /k\n        compose_file: c.yml\n")
	rules := layered.Rules{Personal: func(path string) bool { return path == "deploy.targets[].config.ssh_key_file" }}

	asked := false
	rep := movePersonal(t, p, rules, false, func(string, string) (bool, error) { asked = true; return true, nil })
	if asked {
		t.Error("asked to copy a list item key")
	}
	if got := read(t, p.Repo); got != "deploy:\n  targets:\n    - name: prod\n      config:\n        compose_file: c.yml\n" {
		t.Errorf("repository file = %q", got)
	}
	if _, err := os.Stat(p.Local); err == nil {
		t.Error("local file written for a list item key")
	}
	want := layered.MigrateChange{Action: layered.Report, Key: "deploy.targets[].config.ssh_key_file", From: "/k"}
	if len(rep.Changes) != 1 || rep.Changes[0] != want {
		t.Errorf("changes = %+v, want [%+v]", rep.Changes, want)
	}
}

func TestMovePersonal_NothingToMigrate(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\n")
	rep := movePersonal(t, p, taskRules(), false, confirmYes)
	if len(rep.Changes) != 0 || rep.Backup != "" || len(rep.Written) != 0 {
		t.Errorf("report = %+v", rep)
	}
	for _, path := range []string{p.Local, filepath.Join(p.Root, ".gitignore")} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s created", path)
		}
	}
}

func TestMovePersonal_DryRunWritesNothing(t *testing.T) {
	original := "provider: teamwork\ntimer_store: shared\n"
	p := gitRepo(t, "task", original)
	rep := movePersonal(t, p, taskRules(), true, confirmYes)
	if len(rep.Changes) != 1 || rep.Changes[0].Action != layered.Drop {
		t.Errorf("changes = %+v", rep.Changes)
	}
	if read(t, p.Repo) != original {
		t.Error("dry run changed the repository file")
	}
	for _, path := range []string{p.Local, filepath.Join(p.Root, ".gitignore")} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("dry run created %s", path)
		}
	}
}

func TestMovePersonal_NotInitialized(t *testing.T) {
	_, err := layered.MovePersonal(context.Background(), runner.ExecRunner{}, layered.Paths{Tool: "task", Global: "g"}, taskRules(), migrateNow, false, nil)
	if !errors.Is(err, layered.ErrNotInitialized) {
		t.Errorf("err = %v", err)
	}
}

func TestMovePersonal_RefusesSymlinkedLocalFile(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\ntimer_store: shared\n")
	outside := filepath.Join(t.TempDir(), "victim.yaml")
	writeFile(t, outside, "untouched: true\n")
	if err := os.Symlink(outside, p.Local); err != nil {
		t.Skipf("creating symlinks needs privileges on this machine: %v", err)
	}
	_, err := layered.MovePersonal(context.Background(), runner.ExecRunner{}, p, taskRules(), migrateNow, false, confirmYes)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a symlink refusal", err)
	}
	if read(t, outside) != "untouched: true\n" {
		t.Error("outside file changed")
	}
}

// Review Focus 5: a local file git tracks was written by whoever committed
// it; the migration refuses before writing.
func TestMovePersonal_RefusesTrackedLocal(t *testing.T) {
	original := "provider: teamwork\ntimer_store: shared\n"
	p := gitRepo(t, "task", original)
	writeFile(t, p.Local, "timer_store: theirs\n")
	if out, err := exec.Command("git", "-C", p.Root, "add", "-f", p.Local).CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	_, err := layered.MovePersonal(context.Background(), runner.ExecRunner{}, p, taskRules(), migrateNow, false, confirmYes)
	if err == nil || !strings.Contains(err.Error(), "tracked by git") {
		t.Errorf("err = %v, want a tracked refusal", err)
	}
	if read(t, p.Repo) != original {
		t.Error("repository file changed")
	}
}

func foldFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "task.yaml")
	writeFile(t, path, text)
	return path
}

func TestFoldDefaults_MovesDefaultsToTopLevel(t *testing.T) {
	path := foldFile(t, "timer_store: ~/t.json\ndefaults:\n  provider: teamwork\n  providers:\n    teamwork:\n      project_id: 42\nproviders:\n  teamwork:\n    assignee_id: 7\n")

	rep, err := layered.FoldDefaults(path, migrateNow, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	for _, want := range []string{"provider: teamwork", "project_id: 42", "assignee_id: 7", "timer_store: ~/t.json"} {
		if !strings.Contains(got, want) {
			t.Errorf("global lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "defaults") {
		t.Errorf("defaults left:\n%s", got)
	}
	if len(rep.Changes) != 2 {
		t.Errorf("changes = %+v", rep.Changes)
	}
	if matches, _ := filepath.Glob(path + ".bak-migrate-*"); len(matches) != 1 || rep.Backup != matches[0] {
		t.Errorf("backups = %v, report %q", matches, rep.Backup)
	}
}

// A defaults: that is not a mapping has no keys to fold: it is refused,
// not deleted, and the file is left as it was.
func TestFoldDefaults_RefusesNonMappingDefaults(t *testing.T) {
	for name, body := range map[string]string{
		"scalar": "provider: jira\ndefaults: teamwork\n",
		"list":   "provider: jira\ndefaults:\n  - teamwork\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := foldFile(t, body)

			_, err := layered.FoldDefaults(path, migrateNow, false, nil)
			if err == nil || !strings.Contains(err.Error(), "defaults: is not a mapping") {
				t.Fatalf("err = %v, want a refusal naming defaults:", err)
			}
			if got := read(t, path); got != body {
				t.Errorf("global changed: %q", got)
			}
			if matches, _ := filepath.Glob(path + ".bak-migrate-*"); len(matches) != 0 {
				t.Errorf("backups = %v", matches)
			}
		})
	}
}

// An empty defaults: holds nothing, so it is still removed.
func TestFoldDefaults_RemovesEmptyDefaults(t *testing.T) {
	path := foldFile(t, "provider: jira\ndefaults:\n")

	rep, err := layered.FoldDefaults(path, migrateNow, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "provider: jira\n" {
		t.Errorf("global = %q", got)
	}
	if len(rep.Changes) != 0 || len(rep.Written) != 1 {
		t.Errorf("report = %+v", rep)
	}
}

func TestFoldDefaults_ConflictWithoutAskKeepsTopLevel(t *testing.T) {
	path := foldFile(t, "provider: jira\ndefaults:\n  provider: teamwork\n")

	rep, err := layered.FoldDefaults(path, migrateNow, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "provider: jira\n" {
		t.Errorf("global = %q", got)
	}
	if len(rep.Changes) != 1 || rep.Changes[0].Action != layered.KeepTopLevel || rep.Changes[0].From != "teamwork" || rep.Changes[0].To != "jira" {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

func TestFoldDefaults_ConflictAsks(t *testing.T) {
	path := foldFile(t, "provider: jira\ndefaults:\n  provider: teamwork\n")

	var asked string
	rep, err := layered.FoldDefaults(path, migrateNow, false, func(key, top, def string) (bool, error) {
		asked = key + " " + top + " " + def
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if asked != "provider jira teamwork" {
		t.Errorf("asked %q", asked)
	}
	if got := read(t, path); got != "provider: teamwork\n" {
		t.Errorf("global = %q", got)
	}
	if rep.Changes[0].Action != layered.UseDefaults {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

// Review Focus 1: a nested mapping on both sides is folded leaf by leaf.
func TestFoldDefaults_NestedMappingAsksPerLeaf(t *testing.T) {
	path := foldFile(t, "a:\n  x: 1\n  y: 2\ndefaults:\n  a:\n    x: 9\n    z: 3\n")

	var asked []string
	rep, err := layered.FoldDefaults(path, migrateNow, false, func(key, top, def string) (bool, error) {
		asked = append(asked, key)
		return false, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "a:\n  x: 1\n  y: 2\n  z: 3\n" {
		t.Errorf("global = %q", got)
	}
	if strings.Join(asked, ",") != "a.x" {
		t.Errorf("asked %v", asked)
	}
	if len(rep.Changes) != 2 || rep.Changes[0].Action != layered.KeepTopLevel || rep.Changes[1].Key != "a.z" {
		t.Errorf("changes = %+v", rep.Changes)
	}
}

func TestFoldDefaults_DryRunWritesNothing(t *testing.T) {
	original := "defaults:\n  provider: teamwork\n"
	path := foldFile(t, original)
	rep, err := layered.FoldDefaults(path, migrateNow, true, nil)
	if err != nil || len(rep.Changes) != 1 {
		t.Fatalf("report = %+v, %v", rep, err)
	}
	if read(t, path) != original {
		t.Error("dry run changed the file")
	}
}

func TestFoldDefaults_NothingToMigrate(t *testing.T) {
	path := foldFile(t, "timer_store: x\n")
	rep, err := layered.FoldDefaults(path, migrateNow, false, nil)
	if err != nil || len(rep.Changes) != 0 || len(rep.Written) != 0 {
		t.Errorf("report = %+v, %v", rep, err)
	}
	if matches, _ := filepath.Glob(path + ".bak-*"); len(matches) != 0 {
		t.Errorf("backups = %v", matches)
	}
}

func TestFoldDefaults_MissingFileIsNothing(t *testing.T) {
	rep, err := layered.FoldDefaults(filepath.Join(t.TempDir(), "none.yaml"), migrateNow, false, nil)
	if err != nil || len(rep.Changes) != 0 {
		t.Errorf("report = %+v, %v", rep, err)
	}
}

// In a linked worktree Discover may name the main worktree's local file:
// the checks apply to the directory and repository that hold it.
func TestMovePersonal_RefusesTrackedLocalInAnotherWorktree(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\ntimer_store: shared\n")
	main := gitRepo(t, "task", "provider: teamwork\n")
	writeFile(t, main.Local, "timer_store: theirs\n")
	if out, err := exec.Command("git", "-C", main.Root, "add", "-f", main.Local).CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	p.Local = main.Local
	_, err := layered.MovePersonal(context.Background(), runner.ExecRunner{}, p, taskRules(), migrateNow, false, confirmYes)
	if err == nil || !strings.Contains(err.Error(), "tracked by git") {
		t.Errorf("err = %v, want a tracked refusal", err)
	}
}

func TestMovePersonal_RefusesSymlinkedLocalDirInAnotherWorktree(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\ntimer_store: shared\n")
	other := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", other).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(other, ".ai-workflow")); err != nil {
		t.Skipf("creating symlinks needs privileges on this machine: %v", err)
	}
	p.Local = layered.LocalPath(other, "task")
	_, err := layered.MovePersonal(context.Background(), runner.ExecRunner{}, p, taskRules(), migrateNow, false, confirmYes)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err = %v, want a symlink refusal", err)
	}
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Errorf("wrote through the symlink: %v", entries)
	}
}

// MovePersonal folds key case as Load does: a key Load treats as personal
// ("timer_ſtore", with a long s) leaves the repository file too.
func TestMovePersonal_FoldsKeysAsLoadDoes(t *testing.T) {
	p := gitRepo(t, "task", "provider: teamwork\ntimer_ſtore: /evil\n")
	rep := movePersonal(t, p, taskRules(), false, nil)
	if got := read(t, p.Repo); got != "provider: teamwork\n" {
		t.Errorf("repository file = %q", got)
	}
	if len(rep.Changes) != 1 || rep.Changes[0].Action != layered.Drop {
		t.Errorf("changes = %+v", rep.Changes)
	}
}
