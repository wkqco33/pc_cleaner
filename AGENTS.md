# AGENTS.md — Development Guide

Rules every agent working in the PC Cleaner (`pc_cleaner`) repository must follow.
**This project is developed with TDD (Test-Driven Development).** Write the test first, then the code.

---

## 1. Project Overview

- **Role**: CLI tool that frees disk space by cleaning caches and temporary files on macOS / Windows / Linux.
- **Language**: Go (`go 1.26.6`)
- **CLI framework**: [`github.com/wkqco33/wcli`](https://github.com/wkqco33/wcli) (v0.2.0) — commands/flags/help/version/shell completion. Terminal rendering uses `wcli/rich`.
- **Entry point**: `main.go` (package `main`)
- **Package layout** (code is layered under `internal/`):

  ```text
  main.go                       # CLI entry point: wcli.Command definition + flow composition (thin layer)
  internal/
    cleaner/                    # Actual deletion logic (dir/glob/command) — prints via rich
    scanner/                    # Cache path discovery + size calculation, OS-specific items
    ui/                         # Provides only the FormatBytes formatter (color/rendering is rich)
  ```

- **Build/run tooling**: `Taskfile.yml` (`task build`, `task test`, `task run`, `task clean`).

---

## 2. TDD Workflow (Mandatory)

**Every feature and bug fix must follow this cycle. Do not reorder it.**

1. **RED** — Write a failing test first.
   - Encode the desired behavior/scenario as a test.
   - At this point `go test ./...` must **fail** (compile errors count).
2. **GREEN** — Write the **minimum** code that makes the test pass.
   - Until `go test ./...` passes.
3. **REFACTOR** — Remove duplication, improve naming and structure. Tests must keep passing.

> Never implement first and test later. A failing test must exist before implementation starts.
> If existing code has no tests, pin current behavior first with a characterization test, then change it.

### Example Workflow

```bash
# 1) Write a failing test and run it
go test ./...

# 2) Implement and run again
go test ./...

# 3) Refactor and check coverage/quality
go test ./... -cover
go vet ./...
```

---

## 3. Running Tests

```bash
go test ./...            # All tests
go test ./... -v         # Verbose output
go test ./... -cover     # Coverage check
go test ./<pkg> -run <TestName>   # A single test
go vet ./...             # Static checks
task test                # Via Taskfile (same)
task coverage            # Coverage gate (core packages >= 70%)
```

CI (GitHub Actions `.github/workflows/ci.yml`) also runs `go test ./... -v` and a **core package (`scanner`, `cleaner`) coverage gate of >= 70%**. Coverage below 70% fails CI, so always check with `task coverage` after changes.

Workflow split rules:

- `ci.yml` — on push/PR: **lint (gofmt, go vet), tests, coverage, cross-compile**.
- `release.yml` — **only on `v*` tag push**: build archives + checksums and create a GitHub release.
- New tag release: `git tag v1.2.3 && git push origin v1.2.3`

---

## 4. Test Writing Rules

### 4.1 File Location / Package

- Test files live in the **same directory** as the code under test, named `*_test.go`.
- Use `package <pkg>` (internal test) when unit tests need package internals, and `package <pkg>_test` (external/black-box test) when only testing the public API.
  - Example: `internal/ui/ui_output_test.go` uses `package ui` (internal) — needs access to unexported `output`/`colorEnabled`.

### 4.2 Naming

- Name test functions `Test<Subject>_<Scenario>`.
  - Examples: `TestClean_DryRun`, `TestScanItem_NotExist`, `TestFilterItems_IsCaseInsensitive`.
- Assertion helpers call `t.Helper()` on the first line and use `t.Fatal`/`t.Errorf`.

### 4.3 Required Conventions

- **Temporary resources**: Never touch the real filesystem; use `t.TempDir()` (auto-cleaned). Never delete real system cache paths.
- **Platform-dependent tests**: Use `t.Skip` when an OS is required (e.g. the home directory in `TestGetDiskUsage`).
- **Table-driven**: Use table-driven tests when there are multiple inputs of the same shape (e.g. `TestFormatBytes`).
- **Output verification**: The `ui` package provides an injectable `output io.Writer`. Output tests replace it with `bytes.Buffer`, set `colorEnabled = false` to disable ANSI, and assert. (See `internal/ui/ui_output_test.go`.)
- **Parallel scanning**: `scanner.Scan` uses goroutines, so verify result count/sum accuracy.

### 4.4 Coverage Requirements

- Core logic packages (`scanner`, `cleaner`) must stay at **>= 70%**.
- Verification takes priority over lowering coverage for new logic. Add tests with new features whenever possible.

---

## 5. Architecture / Design Constraints

### 5.1 Internal Package Layering

- Keep `main.go` a **thin layer**. Push business logic down into `internal/` packages.
- Dependency direction: `main` → `cleaner` → `scanner`, `ui`, plus external `wcli` (+ `wcli/rich`). `cleaner` may depend on `scanner`. Reverse dependencies (lower layer referencing a higher layer) are forbidden.

### 5.2 CLI Rules (wcli)

- Build the CLI on `wcli.Command` only; do not use stdlib `flag` directly.
- Print with `rich.Fprintln(w, "[tag]...[/tag]", ...)` or `rich.NewTable(...)`.
- **Use only valid rich markup tags** (`bold`/`dim`/`red`/`green`/`yellow`/`blue`/`magenta`/`cyan`/`white`/`bg-*`, etc.). Invalid tags like `[gray]` render literally and are forbidden; use `[dim]` for gray tones.
- Deterministic test output: `rich.Fprint/Fprintln` strip ANSI automatically for non-terminal writers (`bytes.Buffer`, etc.), so verify output by injecting a buffer via `newApp(&buf, ...)`. (See `main_test.go`.)
- `--version` is registered automatically via the `wcli.Command.Version` field. Attach shell completion by adding `wcli.NewCompletionCommand(root)` via `AddCommand`.

### 5.3 OS-specific Code

- OS-specific item functions in `internal/scanner/` compile on all platforms **without** build tags → testable anywhere.
  - `commonItems()`, `darwinItems()`, `linuxItems()`, `windowsItems()`.
- Platform-only implementations (e.g. `isElevated`, `getPlatformDiskUsage`) must be split with build tags (`//go:build windows` / `//go:build !windows`, etc.).
- When adding a new cache item, it must pass the invariant test (`verifyItemList`): `Name`/`Category` non-empty, `Type` valid, `Dir/Glob` require `Path`, `Command` requires `Command`, nested directory dedup.

### 5.4 Testability

- Do not add package-level mutable state; inject writers/color settings through constructors or struct fields.
- `exec.Command` and `os.*` calls may stay as-is, but test that logic with isolated temporary resources rather than real system state.

---

## 6. Pre-completion Checklist

All of the following must pass before finishing a branch.

```bash
go test ./... -v       # All tests pass
go test ./... -cover   # Coverage requirements met
task coverage          # Coverage gate (core packages >= 70%)
go vet ./...           # No errors
gofmt -l .             # Must print no files (gofmt clean)
go build ./...         # Compiles successfully
```

- Confirm **failing test → implementation → refactor** order for features and bug fixes.
- PRs that add code without tests are rejected.
- When changing OS-specific behavior, add or update the relevant OS tests.

---

## 7. Collaboration Rules

- Before starting a change, first create the failing-test state (RED) and record that step.
- Each commit is best structured as a "RED → GREEN → REFACTOR" cycle.
- Commit messages use an English Conventional Commits prefix + Korean summary.
- License: MIT. Commands (`docker system prune`, `journalctl`, etc.) are sensitive in real use, so tests use harmless commands such as `whoami` only.
