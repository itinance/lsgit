# lsgit — Grouped Worktrees with PR State

**Date:** 2026-07-10
**Status:** Approved for implementation

## Summary

Add a `-p / --pr` flag that lists git worktrees **grouped by repository** and annotates
each branch with its GitHub pull-request state (number + state) when one exists.

## Goals

- Group worktrees that belong to the same repository under one header.
- For each worktree branch, show its PR: `#<number> <STATE>` when a PR exists.
- Reuse existing scanning; keep the default listing behavior untouched.
- Degrade gracefully when `gh` is unavailable or a remote is not on GitHub.

## Non-goals

- Managing/creating/merging PRs.
- Non-GitHub forges (GitLab/Bitbucket). Those simply show no PR info.
- Direct GitHub REST API / token management (we shell out to `gh`).

## Design

### Delivery

- New flag `-p / --pr`. Setting it implies the grouped-by-repository layout.
- No new subcommand; consistent with the existing flag-based CLI.

### Grouping key — true worktree identity

Group by the git **common dir**: `git rev-parse --git-common-dir` resolved to an absolute
path. A main checkout and all its `git worktree add` siblings share one common dir and thus
group together; a separate clone of the same GitHub repo stays a distinct group.

`RepoInfo` gains:
- `CommonDir string` — absolute resolved common dir (grouping key).
- `PR *PRInfo` — attached PR, or nil.

### PR lookup — one `gh` call per group

For each group, run once from the group's main path:

```
gh pr list --state all --json number,state,headRefName,isDraft,url,title
```

Build `map[headRefName]PRInfo`. When a branch has multiple PRs, prefer an **OPEN** one,
otherwise the first returned. Attach each worktree's PR by matching its branch name.
This keeps network cost to one call per repository, not per worktree.

`PRInfo`:
- `Number int`
- `State string` — `OPEN` | `MERGED` | `CLOSED`
- `IsDraft bool`
- `URL string`

The PR-map build + selection is a **pure function** over parsed structs (testable without `gh`).

### Display

Grouped layout with a trailing PR column:

```
  github.com/itinance/lsgit
    lsgit              main              ✓ clean                  #—
    lsgit-feat-x       feature/pr-view   ● 2 changes   ↑2         #142 OPEN
    lsgit-hotfix       hotfix/crash      ✓ clean                  #139 MERGED
    lsgit-draft        feature/wip       ● 5 changes              #145 DRAFT
```

- Colors: **OPEN** green, **DRAFT** dim, **MERGED** magenta, **CLOSED** red.
- No PR → dim `#—`.
- Group header: main worktree's remote URL if present, else its path.

### Error handling

- `gh` not on PATH → print one dim warning line, continue with PR column blank.
- `gh` call fails for a group (non-GitHub remote, no auth, not a repo) → that group's rows
  show `#—`; the run does not fail.
- Detached HEAD (no branch) → no PR lookup.

## Testing

Repo currently has no tests. Add `*_test.go` unit tests for the pure logic:

- Grouping `[]RepoInfo` by `CommonDir` (order preserved, siblings together).
- PR-map build + branch selection (prefers OPEN over merged/closed; handles no-match).
- PR cell rendering for each state incl. empty/no-PR.

`gh`/`git` invocations stay thin wrappers around the pure logic so tests need no network.

## Files touched

- `scanner.go` — `CommonDir`, `gitCommonDir()`, `PRInfo`, `gh` wrapper + pure PR-map builder.
- `display.go` — grouped-by-common-dir renderer with PR column.
- `main.go` — `-p/--pr` flag wiring (implies grouping).
- new `pr_test.go` / `group_test.go` — unit tests.
- `README.md` — document `--pr`.
