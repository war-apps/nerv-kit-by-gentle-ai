# Changelog

All notable changes to this project are documented in this file.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.3.1] - 2026-12-17

### Fixed
- layered: `FoldDefaults` refuses a `defaults:` that is a scalar or a list (`<path>: defaults: is not a mapping: move its value by hand`) and leaves the file unchanged; before, it deleted the value without reporting it
- runner: `ExecRunner.Run` returns within 500ms of its context ending even when a process the command started still holds its output open (git's launcher on Windows); before, it blocked until that process exited, so a deadline did not hold

## [0.3.0] - 2026-12-16

### Added
- layered: `FoldDefaults` (moves a global file's `defaults:` block into its top level) and `MovePersonal` (moves the repository file's personal keys to the local file on a per-key yes; a key inside a list item is removed and reported), with their `MigrateReport`; moved from nerv-task so nerv, nerv-task and nerv-release share them. `MovePersonal` refuses a symlinked or git-tracked local file before writing

## [0.2.0] - 2026-12-15

### Added
- yamldoc: the comment-preserving YAML document editor, moved from nerv (nerv and nerv-release held identical copies)
- layered: three-layer configuration (global, repository, local `.ai-workflow/<tool>.local.yaml`): `Discover` (worktree-aware), `Load` (key-by-key merge, per-leaf sources, personal keys never taken from the repository file, repository-only keys), `Resolved.JSON` (secret-looking values redacted), `Save` to a chosen scope, `EnsureIgnored` (adds `.ai-workflow/*.local.yaml*` to `.gitignore`, covering backups), `Allowed` and `AskScope`

## [0.1.2] - 2026-11-16

### Fixed
- claudeplugin: `Materialize`/`MaterializeBundle` now name the core plugin's marketplace entry after its own `.claude-plugin/plugin.json` `name`, falling back to the marketplace name only when the manifest has none; it previously always used the marketplace name, which broke `claude plugin install` whenever the core plugin's name differed from its marketplace's

## [0.1.1] - 2026-11-13

### Fixed
- atomicfile: a second save in the same second no longer fails on its backup; the backup takes the next free name (`-1`, `-2`, ...) and still never writes through an existing file
- atomicfile: a verification failure after the rename now restores the original content (the restore was refused by the O_EXCL backup copy and the error was ignored)

## [0.1.0] - 2026-11-13

First release: the shared Go library of the NERV ecosystem CLIs, extracted
from nerv with every nerv-specific name turned into a parameter.

### Added
- runner: the command `Runner` seam and its `FakeRunner` test double
- atomicfile: atomic writes with backups that keep the source permissions
- claudeplugin: plugin marketplace materialization, `claude plugin` CLI, `settings.json` editing, installed-plugin lookup
- selfupgrade: GitHub release self-upgrade (channels, `.tar.gz`/`.zip`, checksums, Windows rename-aside) and a fake releases server for tests
- aiworkflow: `ai-workflow/<tool>.yaml` user and project paths, struct-based YAML load and save
