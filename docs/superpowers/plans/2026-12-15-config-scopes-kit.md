# Configuration scopes — nerv-kit Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give the three NERV CLIs one shared, tested implementation of three-layer configuration (global, repository, local): load and merge, personal-key rules, save to a chosen scope, keep the local file out of git, and ask where to save.

**Architecture:** Two new packages. `yamldoc` is nerv's comment-preserving YAML editor moved verbatim (nerv and nerv-release hold identical copies). `layered` builds on `yamldoc`, `atomicfile` and `runner`: it discovers the three paths, merges them into a `Resolved` value with per-leaf sources and warnings, writes one key to one scope, and provides the scope prompt. Consumers (nerv, nerv-task, nerv-release) adopt it in their own plans.

**Tech Stack:** Go 1.26, `gopkg.in/yaml.v3`, existing kit packages `atomicfile`, `runner`, `runner/runnertest`.

**Spec:** `D:\projectsSync\.future\nerv-gentle-ai\docs\superpowers\specs\2026-12-15-config-scopes-design.md` (branch `feature/config-scopes` of nerv-gentle-ai). This plan covers its delivery step 1.

## Global Constraints

- Layer order, highest first: local `.ai-workflow/<tool>.local.yaml`, repository `.ai-workflow/<tool>.yaml`, global `<UserConfigDir>/ai-workflow/<tool>.yaml`, then default.
- Merge: mappings merge recursively key by key; a scalar or a list in a higher layer replaces the lower one whole.
- A personal key in the repository layer is never applied; it produces exactly this warning: `<key> is personal and is ignored in <file>: move it to .ai-workflow/<tool>.local.yaml or your global <tool>.yaml (nerv migrate offers this)`.
- Personal keys inside lists are named with a `[]` segment, e.g. `deploy.targets[].config.ssh_key`.
- The ignore line is exactly `.ai-workflow/*.local.yaml`, appended to `<repoRoot>/.gitignore` unless git already ignores `.ai-workflow/x.local.yaml`.
- Scope prompt: `Save to: [g]lobal, [r]epository (shared), [l]ocal (only me) [g]: `, listing only the allowed choices, in that order, default letter in brackets.
- JSON output redacts values whose last key segment contains `password`, `token` or `secret` (case-insensitive) as `"<redacted>"`.
- Global files are written mode 0600; every write of an existing file takes an `atomicfile` backup.
- Tests never touch the network, the real home, or a real git: git goes through `runner.Runner` with `runnertest.FakeRunner`.
- Build with 0 warnings: `gofmt -l .` empty, `go vet ./...` clean, `go test ./...` green.
- Package rule K7 is amended: `layered` may import `yamldoc`, `atomicfile` and `runner`; `yamldoc` imports nothing from the kit. Record it in `odd/tasks/config-scopes.md`.

## Review Focus

- A repository file that sets a personal key inside a list item (`deploy.targets[1].config.ssh_key`) must not leak the value into `Resolved.Values`, and must warn once per key path, not once per item.
- A local file found only in the main worktree (current worktree has none) is used for reading; `Save(Local)` then writes that same file, not a new one in the worktree.
- `.gitignore` without a trailing newline: the appended line must start on its own line; a second `EnsureIgnored` must not append again.
- An empty or missing layer file, and a layer file that is valid YAML but not a mapping (e.g. a bare list), must not panic: missing/empty is an empty layer, non-mapping is an error naming the file.
- A repo-only key (nerv's `enabled`) set in global or local must not appear in `Resolved.Values`.

---

### Task 1: Move the YAML document editor into `yamldoc`

**Files:**
- Create: `yamldoc/yamldoc.go` (copy of `D:\projectsSync\.future\nerv-gentle-ai\internal\config\yaml.go`, package `yamldoc`, package comment rewritten for the kit)
- Create: `yamldoc/yamldoc_test.go` (copy of nerv's `internal/config/yaml_test.go`), `yamldoc/scalar_roundtrip_test.go` (copy of nerv's `internal/config/scalar_roundtrip_test.go`)
- Modify: `README.md` (packages list)

**Interfaces:**
- Produces: `yamldoc.Parse(text string) *Document`, `(*Document).String()`, `Block`, `SetBlock`, `KeyExists`, `KeyIsInline`, `Scalar(path string) (string, bool)`, `SetScalar(path, value string, opts ...ScalarOption)`, `Raw()`, `WithComment(string)`, `FormatScalarToken(string) string`, `InlineListField`, `SetInlineListField` — the same names and behavior as nerv's `internal/config`.

- [ ] **Step 1:** Copy the two test files with imports changed to `github.com/war-apps/nerv-kit-by-gentle-ai/yamldoc` and package `yamldoc_test`; drop any test that uses nerv's catalogue (none expected: verify with `grep -n "Catalogue\|Managed\|Models" yamldoc/*_test.go`, expected no output).
- [ ] **Step 2:** Run `go test ./yamldoc/`. Expected: FAIL (package has no non-test files).
- [ ] **Step 3:** Copy `yaml.go` as `yamldoc/yamldoc.go`, package `yamldoc`. No behavior change.
- [ ] **Step 4:** Run `go test ./yamldoc/ && go vet ./yamldoc/`. Expected: PASS, 8+ tests from `yaml_test.go` plus the round-trip test.
- [ ] **Step 5:** Add `yamldoc` to the README package list; commit `feat(yamldoc): move the comment-preserving YAML editor into the kit`.

### Task 2: `layered.Load` — merge, sources, personal and repo-only rules

**Files:**
- Create: `layered/layered.go`, `layered/load.go`, `layered/load_test.go`

**Interfaces:**
- Produces:
  ```go
  type Layer string
  const (Default Layer = "default"; Global Layer = "global"; Repo Layer = "repo"; Local Layer = "local")
  type Paths struct {
      Tool   string // "config", "task" or "release"
      Root   string // repository root; "" outside a repository
      Global string // global file path
      Repo   string // repository file path; "" outside a repository
      Local  string // local file to read (see Task 4); "" outside a repository
  }
  type Rules struct {
      Personal func(path string) bool // dotted path, list items as "[]"
      RepoOnly func(path string) bool // read from the repository layer only
  }
  type Resolved struct {
      Values   map[string]any    // merged tree (yaml.v3 decoding into map[string]any)
      Sources  map[string]Layer  // dotted leaf path -> layer; a list is one leaf
      Warnings []string
  }
  func Load(p Paths, r Rules) (Resolved, error)
  ```
  Nil `Personal`/`RepoOnly` mean "no key matches".

- [ ] **Step 1: Write the failing tests** in `layered/load_test.go`, each writing layer files under `t.TempDir()`:
  - `TestLoad_RepoOverridesGlobalKeyByKey`: global `git: {base_branch: main, worktree: true}`, repo `git: {base_branch: develop}` → `Values["git"]` is `{base_branch: develop, worktree: true}`; `Sources["git.base_branch"] == Repo`, `Sources["git.worktree"] == Global`.
  - `TestLoad_LocalOverridesRepo`: repo `a: 1`, local `a: 2` → `a == 2`, source `Local`.
  - `TestLoad_ListReplacesWhole`: global `deploy: {targets: [{name: x}, {name: y}]}`, repo `deploy: {targets: [{name: z}]}` → targets has one item `z`; `Sources["deploy.targets"] == Repo`.
  - `TestLoad_PersonalKeyInRepoIsIgnoredAndWarned`: `Personal` matches `deploy.providers.ssh-compose.ssh_key`; global sets it to `g`, repo to `r` → value `g`, source `Global`, `Warnings` equals exactly one string: `deploy.providers.ssh-compose.ssh_key is personal and is ignored in <repo path>: move it to .ai-workflow/release.local.yaml or your global release.yaml (nerv migrate offers this)`.
  - `TestLoad_PersonalKeyInLocalApplies`: same key in local `l` → value `l`, source `Local`, no warning.
  - `TestLoad_PersonalKeyInsideListItems`: `Personal` matches `deploy.targets[].config.ssh_key`; repo targets `[{name: a, config: {ssh_key: k1}}, {name: b, config: {ssh_key: k2}}]` → items keep `name`, lose `ssh_key`; exactly one warning naming `deploy.targets[].config.ssh_key`.
  - `TestLoad_RepoOnlyKeyIgnoredOutsideRepo`: `RepoOnly` matches `enabled`; global and local `enabled: true`, repo absent key → `Values` has no `enabled`; with repo `enabled: true` → present, source `Repo`.
  - `TestLoad_MissingAndEmptyLayersAreEmpty`: no files at all → empty `Values`, nil error; an empty repo file → same.
  - `TestLoad_NonMappingLayerIsAnError`: repo file `- a\n- b\n` → error containing the repo path.
- [ ] **Step 2:** Run `go test ./layered/`. Expected: FAIL (undefined: Load).
- [ ] **Step 3:** Implement. Decode each file with `yaml.v3` into `map[string]any`; filter the repo layer against `Personal` (walking lists with a `[]` segment, collecting each matching path once, in first-seen order, into `Warnings`) and every non-repo layer against `RepoOnly`; merge global → repo → local recursively; record sources while merging (a non-map value is a leaf).
- [ ] **Step 4:** Run `go test ./layered/ && go vet ./layered/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(layered): load and merge global, repository and local configuration`.

### Task 3: `Resolved.JSON` with redaction

**Files:**
- Create: `layered/json.go`, `layered/json_test.go`

**Interfaces:**
- Produces: `func (r Resolved) JSON() ([]byte, error)` → `{"values": {...}, "sources": {...}, "warnings": [...]}` (warnings omitted when empty), values redacted per Global Constraints; indented with two spaces.

- [ ] **Step 1:** `TestJSON_RedactsSecretLikeKeys`: values `{a: {db_password: x, api_token: y, Client_Secret: z, password_env: DOCKER_PASS, user: u}}` → `db_password`, `api_token`, `Client_Secret` and `password_env` become `"<redacted>"`, `user` stays `u`. (`password_env` holds an env-var name, but the rule is by key name: redacting it is accepted.) `TestJSON_Shape`: decoding the output gives `values`, `sources`, and no `warnings` key when there are none.
- [ ] **Step 2:** `go test ./layered/ -run TestJSON`. Expected: FAIL.
- [ ] **Step 3:** Implement on a deep copy of `Values` (never mutate `r.Values`).
- [ ] **Step 4:** `go test ./layered/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(layered): print the resolved configuration as JSON with secrets redacted`.

### Task 4: `Discover` — the three paths, worktree-aware

**Files:**
- Create: `layered/discover.go`, `layered/discover_test.go`

**Interfaces:**
- Consumes: `runner.Runner`, `aiworkflow.UserConfigPath`, `aiworkflow.ProjectConfigPath`.
- Produces: `func Discover(ctx context.Context, r runner.Runner, home, goos, tool, cwd string) (Paths, error)`; `func LocalPath(root, tool string) string` → `<root>/.ai-workflow/<tool>.local.yaml`.

Git calls, exactly: `git -C <cwd> rev-parse --show-toplevel` (non-zero exit → outside a repository: `Root`, `Repo`, `Local` empty, nil error) and, only when `LocalPath(root, tool)` does not exist, `git -C <root> rev-parse --path-format=absolute --git-common-dir`. When the common dir's base name is `.git`, its parent is the main worktree root; if that root differs from `Root` and has a local file, `Local` is that file; otherwise `Local` is `LocalPath(root, tool)` (which may not exist yet).

- [ ] **Step 1:** Tests with `runnertest.FakeRunner`: `TestDiscover_OutsideRepo` (exit 128 → empty repo paths, `Global` = `aiworkflow.UserConfigPath(home, goos, tool)`); `TestDiscover_InRepo` (`Repo`, `Local` under the toplevel; no `--git-common-dir` call when the local file exists); `TestDiscover_WorktreeFallsBackToMainLocal` (worktree root has no local file, main root has one → `Local` is the main one); `TestDiscover_WorktreeWithoutAnyLocal` (→ `Local` is the worktree's path).
- [ ] **Step 2:** `go test ./layered/ -run TestDiscover`. Expected: FAIL.
- [ ] **Step 3:** Implement; trim the trailing newline of git's stdout; `filepath.Clean` every path.
- [ ] **Step 4:** `go test ./layered/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(layered): discover the global, repository and local files`.

### Task 5: `EnsureIgnored` and `Save`

**Files:**
- Create: `layered/save.go`, `layered/save_test.go`

**Interfaces:**
- Produces:
  ```go
  func EnsureIgnored(ctx context.Context, r runner.Runner, root string) (changed bool, err error)
  var ErrPersonalInRepo = errors.New("personal key cannot be saved to the repository file")
  var ErrNoRepository = errors.New("not inside an initialized repository")
  func Save(ctx context.Context, r runner.Runner, p Paths, scope Layer, key, value string, rules Rules, now time.Time) (written bool, err error)
  ```
  `Save` edits one dotted scalar with `yamldoc.SetScalar` (creating the file when missing), writes with `atomicfile.Save` (backup suffix `bak-configure-`), mode 0600 for `Global`; no write when the text is unchanged. `Repo`/`Local` with `p.Root == ""` → `ErrNoRepository`. `Repo` with a personal key → error wrapping `ErrPersonalInRepo` whose text is `<key> is personal: save it with --scope local or --scope global`. `Local` calls `EnsureIgnored(ctx, r, p.Root)` before writing and writes `p.Local`.

`EnsureIgnored`: `git -C <root> check-ignore -q .ai-workflow/x.local.yaml`; exit 0 → `false, nil`; exit 1 → append the ignore line to `<root>/.gitignore` (prefix a newline when the file is non-empty and lacks a trailing one; create the file when missing) → `true, nil`; any other exit or error → error.

- [ ] **Step 1:** Tests: `TestEnsureIgnored_AlreadyIgnored` (exit 0, `.gitignore` untouched); `TestEnsureIgnored_AppendsOnItsOwnLine` (`.gitignore` = `bin` without newline → `bin\n.ai-workflow/*.local.yaml\n`); `TestEnsureIgnored_CreatesFile`; `TestSave_GlobalCreatesFileWith0600` (skip mode assertion on Windows); `TestSave_RepoRefusesPersonalKey` (`errors.Is(err, ErrPersonalInRepo)`, exact message, file not created); `TestSave_LocalEnsuresIgnoreThenWrites` (FakeRunner records `check-ignore` before the file exists); `TestSave_LocalWritesTheDiscoveredMainFile` (Paths.Local points to the main worktree file → that file changes); `TestSave_OutsideRepository` (`ErrNoRepository`); `TestSave_UnchangedIsNoWrite` (`written == false`, no backup file).
- [ ] **Step 2:** `go test ./layered/ -run "TestSave|TestEnsureIgnored"`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./layered/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(layered): save one key to a chosen scope and keep local files out of git`.

### Task 6: `Allowed` and `AskScope`

**Files:**
- Create: `layered/prompt.go`, `layered/prompt_test.go`

**Interfaces:**
- Produces:
  ```go
  func Allowed(initialized, personal bool) []Layer // order Global, Repo, Local
  func AskScope(in *bufio.Reader, out io.Writer, allowed []Layer, def Layer) (Layer, error)
  ```
  `Allowed`: not initialized → `[Global]`; initialized → `[Global, Repo, Local]`, minus `Repo` when `personal`. `AskScope` prints the prompt per Global Constraints, accepts `g`/`r`/`l` or the full word (case-insensitive) among `allowed`, empty line or EOF → `def`; an invalid answer re-asks, three invalid answers → error `no valid scope chosen`. With one allowed choice it returns it without printing.

- [ ] **Step 1:** Tests: `TestAllowed` (the three cases); `TestAskScope_PromptText` (all three → exact text `Save to: [g]lobal, [r]epository (shared), [l]ocal (only me) [g]: `; `{Global, Local}` def `Local` → `Save to: [g]lobal, [l]ocal (only me) [l]: `); `TestAskScope_DefaultOnEmptyAndEOF`; `TestAskScope_RejectsDisallowedThenAccepts` (`r` when Repo not allowed, then `l`); `TestAskScope_GivesUpAfterThree`; `TestAskScope_SingleChoiceDoesNotAsk` (empty output).
- [ ] **Step 2:** `go test ./layered/ -run "TestAllowed|TestAskScope"`. Expected: FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./layered/`. Expected: PASS.
- [ ] **Step 5:** Commit `feat(layered): ask where to save a configuration key`.

### Task 7: Docs, ODD record, full gate

**Files:**
- Modify: `README.md` (the `layered` package: layers, merge rule, personal rule, local file and ignore line, `Discover`/`Load`/`Save`/`AskScope`/`JSON`)
- Modify: `CHANGELOG.md` (Unreleased: the two packages)
- Create: `odd/tasks/config-scopes.md` (header, specs pointing to this plan and the design, tasks table with commits, log with L1 = the user's request quoted from the design's Intent and the K7 amendment)

- [ ] **Step 1:** Write the docs.
- [ ] **Step 2:** Run `gofmt -l .` (expected: no output), `go vet ./...` (expected: no output), `go test -count=1 ./...` (expected: every package `ok`).
- [ ] **Step 3:** Commit `docs(layered): document configuration scopes`.

Release of the kit (tag `v0.2.0`) is the maintainer's step after the PR merges; the consumer plans (nerv, nerv-task, nerv-release) start from that version.
