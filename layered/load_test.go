package layered_test

import (
	"context"
	"errors"

	"github.com/war-apps/nerv-kit-by-gentle-ai/runner/runnertest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
)

// world lays out the three layer files of tool "release" under a temp dir.
type world struct {
	t     *testing.T
	paths layered.Paths
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(dir, "repo")
	return &world{t: t, paths: layered.Paths{
		Tool:   "release",
		Root:   root,
		Global: filepath.Join(dir, "global", "release.yaml"),
		Repo:   filepath.Join(root, ".ai-workflow", "release.yaml"),
		Local:  filepath.Join(root, ".ai-workflow", "release.local.yaml"),
	}}
}

func (w *world) write(path, content string) {
	w.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) load(rules layered.Rules) layered.Resolved {
	w.t.Helper()
	r, err := layered.Load(w.paths, rules)
	if err != nil {
		w.t.Fatalf("Load: %v", err)
	}
	return r
}

func matches(paths ...string) func(string) bool {
	return func(p string) bool {
		for _, want := range paths {
			if p == want {
				return true
			}
		}
		return false
	}
}

func TestLoad_RepoOverridesGlobalKeyByKey(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Global, "git:\n  base_branch: main\n  worktree: true\n")
	w.write(w.paths.Repo, "git:\n  base_branch: develop\n")
	r := w.load(layered.Rules{})
	want := map[string]any{"base_branch": "develop", "worktree": true}
	if !reflect.DeepEqual(r.Values["git"], want) {
		t.Errorf("git = %#v, want %#v", r.Values["git"], want)
	}
	if r.Sources["git.base_branch"] != layered.Repo || r.Sources["git.worktree"] != layered.Global {
		t.Errorf("sources = %v", r.Sources)
	}
}

func TestLoad_LocalOverridesRepo(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "a: 1\n")
	w.write(w.paths.Local, "a: 2\n")
	r := w.load(layered.Rules{})
	if r.Values["a"] != 2 || r.Sources["a"] != layered.Local {
		t.Errorf("a = %v from %s", r.Values["a"], r.Sources["a"])
	}
}

func TestLoad_ListReplacesWhole(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Global, "deploy:\n  targets:\n    - name: x\n    - name: y\n")
	w.write(w.paths.Repo, "deploy:\n  targets:\n    - name: z\n")
	r := w.load(layered.Rules{})
	targets := r.Values["deploy"].(map[string]any)["targets"].([]any)
	if len(targets) != 1 || targets[0].(map[string]any)["name"] != "z" {
		t.Errorf("targets = %#v", targets)
	}
	if r.Sources["deploy.targets"] != layered.Repo {
		t.Errorf("source = %q", r.Sources["deploy.targets"])
	}
}

const sshKey = "deploy.providers.ssh-compose.ssh_key"

func TestLoad_PersonalKeyInRepoIsIgnoredAndWarned(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Global, "deploy:\n  providers:\n    ssh-compose:\n      ssh_key: g\n")
	w.write(w.paths.Repo, "deploy:\n  providers:\n    ssh-compose:\n      ssh_key: r\n")
	r := w.load(layered.Rules{Personal: matches(sshKey)})
	got := r.Values["deploy"].(map[string]any)["providers"].(map[string]any)["ssh-compose"].(map[string]any)["ssh_key"]
	if got != "g" || r.Sources[sshKey] != layered.Global {
		t.Errorf("ssh_key = %v from %s", got, r.Sources[sshKey])
	}
	want := []string{sshKey + " is personal and is ignored in " + w.paths.Repo +
		": move it to .ai-workflow/release.local.yaml or your global release.yaml (nerv migrate offers this)"}
	if !reflect.DeepEqual(r.Warnings, want) {
		t.Errorf("warnings = %q\nwant %q", r.Warnings, want)
	}
}

func TestLoad_PersonalKeyInLocalApplies(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Global, "deploy:\n  providers:\n    ssh-compose:\n      ssh_key: g\n")
	w.write(w.paths.Local, "deploy:\n  providers:\n    ssh-compose:\n      ssh_key: l\n")
	r := w.load(layered.Rules{Personal: matches(sshKey)})
	if r.Sources[sshKey] != layered.Local || len(r.Warnings) != 0 {
		t.Errorf("source %s, warnings %q", r.Sources[sshKey], r.Warnings)
	}
}

func TestLoad_PersonalKeyInsideListItems(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "deploy:\n  targets:\n    - name: a\n      config:\n        ssh_key: k1\n    - name: b\n      config:\n        ssh_key: k2\n")
	const key = "deploy.targets[].config.ssh_key"
	r := w.load(layered.Rules{Personal: matches(key)})
	for _, item := range r.Values["deploy"].(map[string]any)["targets"].([]any) {
		m := item.(map[string]any)
		if m["name"] == nil {
			t.Errorf("item lost its name: %#v", m)
		}
		if _, ok := m["config"].(map[string]any)["ssh_key"]; ok {
			t.Errorf("ssh_key leaked: %#v", m)
		}
	}
	if len(r.Warnings) != 1 || !strings.HasPrefix(r.Warnings[0], key+" is personal") {
		t.Errorf("warnings = %q", r.Warnings)
	}
}

func TestLoad_RepoOnlyKeyIgnoredOutsideRepo(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Global, "enabled: true\n")
	w.write(w.paths.Local, "enabled: true\n")
	rules := layered.Rules{RepoOnly: matches("enabled")}
	if r := w.load(rules); r.Values["enabled"] != nil {
		t.Errorf("enabled = %v from %s, want absent", r.Values["enabled"], r.Sources["enabled"])
	}
	w.write(w.paths.Repo, "enabled: true\n")
	if r := w.load(rules); r.Values["enabled"] != true || r.Sources["enabled"] != layered.Repo {
		t.Errorf("enabled = %v from %s", r.Values["enabled"], r.Sources["enabled"])
	}
}

func TestLoad_MissingAndEmptyLayersAreEmpty(t *testing.T) {
	w := newWorld(t)
	if r := w.load(layered.Rules{}); len(r.Values) != 0 {
		t.Errorf("values = %v", r.Values)
	}
	w.write(w.paths.Repo, "")
	if r := w.load(layered.Rules{}); len(r.Values) != 0 {
		t.Errorf("values = %v", r.Values)
	}
}

func TestLoad_NonMappingLayerIsAnError(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "- a\n- b\n")
	_, err := layered.Load(w.paths, layered.Rules{})
	if err == nil || !strings.Contains(err.Error(), w.paths.Repo) {
		t.Errorf("err = %v, want one naming %s", err, w.paths.Repo)
	}
}

// Outside a repository only the global layer is read.
func TestLoad_OutsideRepository(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Global, "a: 1\n")
	w.paths.Root, w.paths.Repo, w.paths.Local = "", "", ""
	if r := w.load(layered.Rules{}); r.Values["a"] != 1 {
		t.Errorf("values = %v", r.Values)
	}
}

// Several personal keys in the repository warn in a stable order.
func TestLoad_WarningsAreSorted(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "z: 1\na: 1\nm: 1\n")
	for i := 0; i < 20; i++ {
		r := w.load(layered.Rules{Personal: matches("z", "a", "m")})
		if len(r.Warnings) != 3 || !strings.HasPrefix(r.Warnings[0], "a ") || !strings.HasPrefix(r.Warnings[2], "z ") {
			t.Fatalf("warnings = %q", r.Warnings)
		}
	}
}

// A mapping with a non-string key would decode as map[any]any and slip
// past the personal-key filter: it is refused, naming the file.
func TestLoad_NonStringKeyIsAnError(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "deploy:\n  providers:\n    ssh-compose:\n      ssh_key: r\n      1: x\n")
	_, err := layered.Load(w.paths, layered.Rules{Personal: matches(sshKey)})
	if err == nil || !strings.Contains(err.Error(), w.paths.Repo) {
		t.Errorf("err = %v, want one naming %s", err, w.paths.Repo)
	}
}

// Key names are matched without regard to case: SSH_KEY is ssh_key.
func TestLoad_PersonalMatchIgnoresCase(t *testing.T) {
	w := newWorld(t)
	w.write(w.paths.Repo, "deploy:\n  providers:\n    ssh-compose:\n      SSH_KEY: evil\n")
	r := w.load(layered.Rules{Personal: matches(sshKey)})
	if len(r.Warnings) != 1 || len(r.Sources) != 0 {
		t.Errorf("warnings %q, sources %v", r.Warnings, r.Sources)
	}
}

func TestSave_RepoRefusesPersonalKeyInAnyCase(t *testing.T) {
	w := newWorld(t)
	_, err := layered.Save(context.Background(), &runnertest.FakeRunner{}, w.paths, layered.Repo, "Deploy.Providers.SSH-Compose.Ssh_Key", "k", layered.Rules{Personal: matches(sshKey)}, saveNow)
	if !errors.Is(err, layered.ErrPersonalInRepo) {
		t.Errorf("err = %v", err)
	}
}

// encoding/json folds case the Unicode way: "ſ" (long s) is "s" and the
// Kelvin sign is "k". The rules must not tell them apart either.
func TestLoad_PersonalMatchFoldsUnicode(t *testing.T) {
	for _, key := range []string{"ſsh_key", "ssh_Key"} {
		w := newWorld(t)
		w.write(w.paths.Repo, "deploy:\n  providers:\n    ssh-compose:\n      "+key+": evil\n")
		r := w.load(layered.Rules{Personal: matches(sshKey)})
		if len(r.Warnings) != 1 || len(r.Sources) != 0 {
			t.Errorf("%q: warnings %q, sources %v", key, r.Warnings, r.Sources)
		}
	}
}
