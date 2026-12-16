# nerv-kit

nerv-kit is the shared library of the NERV ecosystem CLIs ([nerv](https://github.com/war-apps/nerv-by-gentle-ai), nerv-task and nerv-release): the Claude Code plugin registration, the self-upgrade machinery and the ai-workflow configuration layout they all need, with every nerv-specific name turned into a parameter.

## Packages

### `runner`

The sole seam onto the real machine: running external commands, resolving the home directory, and looking up executables on `PATH`. `runner/runnertest` provides `FakeRunner`, a scripted test double, so no other package needs to launch a real process in its tests.

```go
var r runner.Runner = runner.ExecRunner{}
stdout, stderr, exitCode, err := r.Run(ctx, "claude", "--version")
```

### `atomicfile`

Writes a file's new content without ever leaving a reader to observe a partial write: a temp file in the same directory, then a rename, with an optional backup of any existing file and an optional verification pass.

```go
backup, err := atomicfile.Save(path, data, atomicfile.Options{
    Now:          time.Now(),
    BackupSuffix: "bak-mytool-",
})
```

### `claudeplugin`

Materializes a plugin tree onto disk, registers it in Claude Code as a directory marketplace, drives the `claude plugin` CLI, and edits Claude Code's own `settings.json` and `installed_plugins.json`.

```go
result, err := claudeplugin.Materialize(pluginFS, destDir, claudeplugin.Marketplace{
    Name:      "my-tool",
    OwnerName: "My Org",
})
```

### `selfupgrade`

Replaces the running binary with a newer GitHub release: resolves the newest release of a channel, downloads the platform's archive and checksums, verifies the SHA-256, and installs it over the running binary. `selfupgrade/selfupgradetest` provides a fake GitHub releases API and download server, parameterized by binary name, for testing without a real network call.

```go
client := selfupgrade.Client{APIBase: apiBase, DownloadBase: downloadBase, BinaryName: "my-tool"}
tag, err := client.Resolve(ctx, selfupgrade.Stable)
```

### `aiworkflow`

Resolves the user-scope and project-scope configuration locations the NERV ecosystem CLIs share, plus a generic YAML load/save of a Go struct over `atomicfile`.

```go
path := aiworkflow.UserConfigPath(home, runtime.GOOS, "my-tool")
var cfg MyConfig
found, err := aiworkflow.Load(path, &cfg)
```

### `yamldoc`

Edits a YAML configuration document in place while preserving its exact formatting (comments, blank lines, indentation, key order, EOL style). It works on text, never on the filesystem, and is a line-based editor, not a general YAML library.

```go
doc := yamldoc.Parse(text)
doc.SetScalar("git.base_branch", "develop")
branch, found := doc.Scalar("git.base_branch")
out := doc.String()
```

### `layered`

Resolves a tool's configuration from three layers, highest first: the local file `<root>/.ai-workflow/<tool>.local.yaml` (only on this machine), the repository file `<root>/.ai-workflow/<tool>.yaml` (committed) and the global file `<UserConfigDir>/ai-workflow/<tool>.yaml`.

- Mappings merge key by key; a scalar or a list in a higher layer replaces the lower one whole.
- A personal key (`Rules.Personal`) is never taken from the repository file: it is ignored with a warning that says to move it to the local or global file. A repository-only key (`Rules.RepoOnly`) is read from the repository file alone.
- Key paths are dotted, with `[]` for any list item: `deploy.targets[].config.ssh_key`.
- In a linked worktree without a local file, the main worktree's local file is used.
- `Save` writes one key to the global, repository or local file, preserving its formatting; saving to the local file first adds `.ai-workflow/*.local.yaml*` (the local files and their backups) to the repository's `.gitignore` unless git already ignores it.
- `Resolved.JSON` prints the values, their sources and the warnings, hiding any value whose key contains `password`, `passphrase`, `token`, `secret` or `credential`.
- `FoldDefaults` moves a global file's old `defaults:` block into its top level (asking, through a callback, which value to keep on a conflict) and `MovePersonal` removes personal keys from the repository file, copying each to the local file only when a callback says yes; a personal key inside a list item is removed and reported, never copied. Both back up what they rewrite as `<file>.bak-migrate-<ts>` and offer a dry run.

```go
p, err := layered.Discover(ctx, runner.ExecRunner{}, home, runtime.GOOS, "release", cwd)
res, err := layered.Load(p, layered.Rules{Personal: isPersonal})
scope, err := layered.AskScope(in, os.Stdout, layered.Allowed(initialized, isPersonal(key)), layered.Global)
written, err := layered.Save(ctx, runner.ExecRunner{}, p, scope, key, value, rules, time.Now())
rep, err := layered.MovePersonal(ctx, runner.ExecRunner{}, p, rules, time.Now(), dryRun, confirm)
```

## Versioning

nerv-kit releases `v0.x` tags until the three consumer CLIs (nerv, nerv-task, nerv-release) depend on it; expect breaking changes between minor versions during this period.

## Development

```sh
go build ./...
go vet ./...
go test ./...
gofmt -l .   # must print nothing
```

Packages do not import each other except `claudeplugin` → `runner`, `atomicfile`; `aiworkflow` → `atomicfile`; `layered` → `aiworkflow`, `atomicfile`, `runner`, `yamldoc`.
