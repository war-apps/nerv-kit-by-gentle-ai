# nerv-kit: configuration scopes (global, repository, local)

Objective: one shared, tested implementation of three-layer configuration for nerv, nerv-task and nerv-release (delivery step 1 of the ecosystem design).
Design: `war-apps/nerv-by-gentle-ai` → `docs/superpowers/specs/2026-12-15-config-scopes-design.md` (branch `feature/config-scopes`). Plan: `docs/superpowers/plans/2026-12-15-config-scopes-kit.md`.
Branch: `feature/config-scopes` from `develop`. Delivery: one PR to `develop`; tag `v0.2.0` after merge. TDD: strict; runner `go test ./...`.

## Specs

- **C1** Package `yamldoc`: nerv's comment-preserving YAML editor moved verbatim (nerv and nerv-release hold identical copies).
- **C2** `layered.Load`: layers local > repository > global > default; mappings merge key by key, scalars and lists replace whole; per-leaf sources; a personal key in the repository layer is ignored with the warning `<key> is personal and is ignored in <file>: move it to .ai-workflow/<tool>.local.yaml or your global <tool>.yaml (nerv migrate offers this)`; `[]` path segment for list items; repository-only keys.
- **C3** `Resolved.JSON` redacts secret-looking values.
- **C4** `Discover`: three paths, worktree-aware local file.
- **C5** `Save` to a scope (global and local files mode 0600) and `EnsureIgnored` with the line `.ai-workflow/*.local.yaml*` (local files and their backups).
- **C6** `Allowed` and `AskScope` with the prompt `Save to: [g]lobal, [r]epository (shared), [l]ocal (only me) [g]: `.
- **K7 amended:** `layered` imports `aiworkflow`, `atomicfile`, `runner` and `yamldoc`; `yamldoc` imports nothing from the kit. The comment-preserving editor is no longer nerv-only: two consumers share it.

## Tasks

| ID | Specs | Route | Status | Commit |
|---|---|---|---|---|
| T1 | C1 | inline | done: RED (no package) → GREEN, 9 tests | d33ea77 |
| T2 | C2 | inline | done: RED → GREEN | 8d61b00, 2adc253 |
| T3 | C3 | inline | done: RED → GREEN | 67fa934, cedb581 |
| T4 | C4 | inline | done: RED → GREEN; checked once against a real git checkout | 17707d5 |
| T5 | C5 | inline | done: RED → GREEN | 5711bee |
| T6 | C6 | inline | done: RED → GREEN | c9150fb |
| T7 | docs | inline | done: README, CHANGELOG, this record | 18246f9 |
| R1 | C2, C5 | inline | done: final review fixes, RED → GREEN | be2a080, 0fdcbb7 |

## Log

- **L1** (2026-12-15) The user's request (Project 2): "un selector de alcance global/repo para toda configuración, y limpieza general de configuraciones viejas"; "la configuración puede ser global o de repo, donde la de repo pisa la global"; "hagamos lo de los archivos .local, que el cli lo agregue al gitignore"; "la migracion se debe ofrecer"; initialization stays each tool's switch ("vamos por la segunda"). Approach A (shared resolver in nerv-kit) approved; executed natively.
- **L2** (2026-12-15) Security review findings fixed: a mapping with a non-string key decoded as `map[any]any` and slipped past the personal-key filter (now refused, 2adc253); a list or mapping under a secret-looking key printed in clear, and redaction now also covers `passphrase` and `credential` (cedb581).
- **L3** (2026-12-15) Rulings: warnings sorted (map order was random); `Save` trims the leading blank line `yamldoc` adds to a new file, keeping `yamldoc` verbatim.
- **L4** (2026-12-15) Local file written mode 0600 (security review, be2a080). Final whole-branch review: backups of the local file escaped the ignore line (critical; line widened to `.ai-workflow/*.local.yaml*`), `Save` let a key under a personal mapping into the repository file, and personal matching was case-sensitive (rules now see case-folded paths, Unicode folding included: 0fdcbb7 and the next fix) — all fixed in 0fdcbb7. Deferred minors: ignore rule written to the linked worktree when the local file lives in the main one; git < 2.31 skips the worktree fallback silently; a repo-only key saved to global/local gets no warning; an existing 0644 global file's backup stays 0644; a CRLF `.gitignore` gets an LF line.
