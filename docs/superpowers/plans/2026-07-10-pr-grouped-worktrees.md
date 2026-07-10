# Grouped Worktrees with PR State — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a `-p / --pr` flag that lists git worktrees grouped by repository and annotates each branch with its GitHub pull-request number and state.

**Architecture:** Reuse the existing scan. When `--pr` is set, populate each `RepoInfo` with its git common-dir, group repos by that common-dir (true worktree identity), fetch PRs once per group via the `gh` CLI, attach each branch's PR, and render a grouped layout with a trailing PR column. Pure helpers (`buildPRMap`, `groupByCommonDir`, `prCell`) are unit-tested; `gh`/`git` stay thin wrappers.

**Tech Stack:** Go 1.23, cobra, fatih/color, `gh` CLI (shelled out), `encoding/json` (stdlib).

## Global Constraints

- Zero new Go module dependencies — `gh` is an external runtime tool invoked via `os/exec`, not a Go import; JSON parsing uses stdlib `encoding/json`.
- `--pr` must degrade gracefully: `gh` missing → one dim warning, PR column blank; per-group `gh` failure → that group's rows show `#—`; the run never fails because of PR lookup.
- One `gh` call per repository group, never per worktree.
- Grouping key is the absolute git common-dir. Detached HEAD (branch like `HEAD:abc123`) gets no PR lookup.
- PR cell colors: OPEN green, DRAFT dim, MERGED magenta, CLOSED red, no-PR dim `#—`.
- Follow existing code style in `scanner.go` / `display.go`; extra git subprocesses (common-dir, remote URL) run only when `--pr` (or their existing flag) is set.

---

### Task 1: Scanner — data model, git/gh wrappers, pure PR-map builder

**Files:**
- Modify: `scanner.go`
- Test: `pr_test.go` (create)

**Interfaces:**
- Consumes: existing `RepoInfo`, `gitInfo(path string) RepoInfo`, `flagURL`.
- Produces:
  - `RepoInfo` gains `CommonDir string` and `PR *PRInfo`.
  - `type PRInfo struct { Number int; State string; IsDraft bool; URL string }`
  - `type ghPR struct { Number int; State string; HeadRefName string; IsDraft bool; URL string }` with json tags.
  - `func gitCommonDir(path string) string`
  - `func ghListPRs(path string) ([]ghPR, error)`
  - `func buildPRMap(prs []ghPR) map[string]PRInfo`
  - New package var `flagPR bool` (declared in main.go Task 3; reference it here — for Task 1 declare it locally is NOT needed since Go package-level var can be defined in main.go. To keep Task 1 compilable in isolation, add the field reads guarded by `flagURL || flagPR`; `flagPR` will be declared in Task 3. If compiling Task 1 alone, temporarily the reference is fine only once Task 3 lands — implementer: add `var flagPR bool` to main.go is Task 3; for Task 1 tests do not depend on flagPR.)

- [ ] **Step 1: Write failing tests for `buildPRMap`**

Add to `pr_test.go`:

```go
package main

import (
	"reflect"
	"testing"
)

func TestBuildPRMap_PrefersOpen(t *testing.T) {
	prs := []ghPR{
		{Number: 10, State: "CLOSED", HeadRefName: "feat"},
		{Number: 11, State: "OPEN", HeadRefName: "feat"},
	}
	m := buildPRMap(prs)
	if got := m["feat"].Number; got != 11 {
		t.Fatalf("want open PR #11, got #%d (state %s)", got, m["feat"].State)
	}
}

func TestBuildPRMap_KeepsFirstWhenNoneOpen(t *testing.T) {
	prs := []ghPR{
		{Number: 5, State: "MERGED", HeadRefName: "hot"},
		{Number: 6, State: "CLOSED", HeadRefName: "hot"},
	}
	m := buildPRMap(prs)
	if m["hot"].Number != 5 {
		t.Fatalf("want first non-open PR #5, got #%d", m["hot"].Number)
	}
}

func TestBuildPRMap_CarriesFields(t *testing.T) {
	m := buildPRMap([]ghPR{{Number: 7, State: "OPEN", HeadRefName: "b", IsDraft: true, URL: "u"}})
	want := PRInfo{Number: 7, State: "OPEN", IsDraft: true, URL: "u"}
	if !reflect.DeepEqual(m["b"], want) {
		t.Fatalf("want %+v, got %+v", want, m["b"])
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./... -run TestBuildPRMap -v`
Expected: FAIL — `undefined: ghPR`, `undefined: buildPRMap`, `undefined: PRInfo`.

- [ ] **Step 3: Add types and `buildPRMap` to `scanner.go`**

Add near the top of `scanner.go` (after the `RepoInfo` struct), and add `"encoding/json"` to the import block:

```go
// PRInfo holds the GitHub pull-request state for a branch.
type PRInfo struct {
	Number  int
	State   string // OPEN, MERGED, CLOSED
	IsDraft bool
	URL     string
}

// ghPR mirrors the JSON returned by `gh pr list --json ...`.
type ghPR struct {
	Number      int    `json:"number"`
	State       string `json:"state"`
	HeadRefName string `json:"headRefName"`
	IsDraft     bool   `json:"isDraft"`
	URL         string `json:"url"`
}

// buildPRMap indexes PRs by head branch. When a branch has several PRs it
// prefers an OPEN one; otherwise the first one returned wins.
func buildPRMap(prs []ghPR) map[string]PRInfo {
	m := map[string]PRInfo{}
	for _, p := range prs {
		cur, ok := m[p.HeadRefName]
		if !ok || (p.State == "OPEN" && cur.State != "OPEN") {
			m[p.HeadRefName] = PRInfo{Number: p.Number, State: p.State, IsDraft: p.IsDraft, URL: p.URL}
		}
	}
	return m
}
```

Add the two new fields to `RepoInfo`:

```go
	RemoteURL string
	CommonDir string // absolute git common-dir (worktree grouping key)
	PR        *PRInfo
	Error     string
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./... -run TestBuildPRMap -v`
Expected: PASS (3 tests).

- [ ] **Step 5: Add `gitCommonDir` and `ghListPRs` wrappers**

Add to `scanner.go`:

```go
// gitCommonDir returns the absolute git common-dir for a checkout, which is
// shared by a repository's main worktree and all its linked worktrees.
func gitCommonDir(path string) string {
	out, err := exec.Command("git", "-C", path, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ghListPRs lists all PRs (any state) for the GitHub repo at path via the gh CLI.
func ghListPRs(path string) ([]ghPR, error) {
	cmd := exec.Command("gh", "pr", "list", "--state", "all",
		"--json", "number,state,headRefName,isDraft,url", "--limit", "300")
	cmd.Dir = path
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var prs []ghPR
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, err
	}
	return prs, nil
}
```

- [ ] **Step 6: Populate `CommonDir` in `gitInfo` when grouping/PR is active**

In `gitInfo`, change the remote-URL guard and add common-dir capture. Replace the `if flagURL {` block with:

```go
	// Remote URL / common-dir (only when requested, to avoid extra subprocesses).
	if flagURL || flagPR {
		out, err = exec.Command("git", "-C", path, "remote", "get-url", "origin").Output()
		if err == nil {
			info.RemoteURL = strings.TrimSpace(string(out))
		}
	}
	if flagPR {
		info.CommonDir = gitCommonDir(path)
	}
```

(`flagPR` is declared in Task 3. This file will not compile standalone until Task 3 adds the var; that is expected — Task 1 tests exercise only the pure helpers and do not reference `flagPR`.)

- [ ] **Step 7: Run the pure-helper tests again**

Run: `go test ./... -run 'TestBuildPRMap' -v`
Expected: still PASS. (Full `go build` is completed in Task 3 once `flagPR` exists.)

- [ ] **Step 8: Commit**

```bash
git add scanner.go pr_test.go
git commit -m "feat: add PR model, git common-dir + gh wrappers, buildPRMap"
```

---

### Task 2: Display — group by common-dir and render PR column

**Files:**
- Modify: `display.go`
- Test: `pr_test.go` (append)

**Interfaces:**
- Consumes: `RepoInfo` (with `CommonDir`, `RemoteURL`, `PR`), `PRInfo`, color vars (`bold`, `cyan`, `dim`, `green`, `yellow`, `red`), `ghListPRs`, `buildPRMap`, `flagPR`, `printSummary`, `columnWidths`.
- Produces:
  - `func groupByCommonDir(repos []RepoInfo) []repoGroup` where `type repoGroup struct { key, label string; repos []RepoInfo }`
  - `func prCell(pr *PRInfo) string`
  - `func displayPR(repos []RepoInfo)` — orchestrates group → gh fetch → attach → render.
  - `magenta` color var.

- [ ] **Step 1: Write failing tests for `groupByCommonDir` and `prCell`**

Append to `pr_test.go`:

```go
import "github.com/fatih/color" // add to existing import block

func TestGroupByCommonDir_SiblingsTogetherOrderPreserved(t *testing.T) {
	repos := []RepoInfo{
		{Name: "main", IsRepo: true, CommonDir: "/r/.git"},
		{Name: "other", IsRepo: true, CommonDir: "/z/.git"},
		{Name: "feat", IsRepo: true, CommonDir: "/r/.git"},
	}
	groups := groupByCommonDir(repos)
	if len(groups) != 2 {
		t.Fatalf("want 2 groups, got %d", len(groups))
	}
	if groups[0].key != "/r/.git" || len(groups[0].repos) != 2 {
		t.Fatalf("first group should be /r/.git with 2 repos, got %s with %d", groups[0].key, len(groups[0].repos))
	}
	if groups[0].repos[0].Name != "main" || groups[0].repos[1].Name != "feat" {
		t.Fatalf("order not preserved: %+v", groups[0].repos)
	}
}

func TestPRCell(t *testing.T) {
	color.NoColor = true
	cases := []struct {
		pr   *PRInfo
		want string
	}{
		{nil, "#—"},
		{&PRInfo{Number: 142, State: "OPEN"}, "#142 OPEN"},
		{&PRInfo{Number: 139, State: "MERGED"}, "#139 MERGED"},
		{&PRInfo{Number: 5, State: "CLOSED"}, "#5 CLOSED"},
		{&PRInfo{Number: 9, State: "OPEN", IsDraft: true}, "#9 DRAFT"},
	}
	for _, c := range cases {
		if got := prCell(c.pr); got != c.want {
			t.Errorf("prCell(%+v) = %q, want %q", c.pr, got, c.want)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./... -run 'TestGroupByCommonDir|TestPRCell' -v`
Expected: FAIL — `undefined: groupByCommonDir`, `undefined: prCell`.

- [ ] **Step 3: Add `magenta` color var**

In `display.go`, add to the color var block:

```go
	magenta = color.New(color.FgMagenta)
```

- [ ] **Step 4: Implement `groupByCommonDir` and `prCell`**

Add to `display.go`:

```go
type repoGroup struct {
	key   string // git common-dir
	label string // remote URL if present, else common-dir
	repos []RepoInfo
}

// groupByCommonDir groups repos sharing a git common-dir (a main worktree and
// its linked worktrees), preserving first-seen order. Non-repo entries are dropped.
func groupByCommonDir(repos []RepoInfo) []repoGroup {
	var order []string
	m := map[string]*repoGroup{}
	for _, r := range repos {
		if !r.IsRepo {
			continue
		}
		key := r.CommonDir
		if key == "" {
			key = r.Path // ungroupable repos stand alone
		}
		g, ok := m[key]
		if !ok {
			g = &repoGroup{key: key}
			m[key] = g
			order = append(order, key)
		}
		if g.label == "" && r.RemoteURL != "" {
			g.label = r.RemoteURL
		}
		g.repos = append(g.repos, r)
	}
	out := make([]repoGroup, 0, len(order))
	for _, k := range order {
		g := m[k]
		if g.label == "" {
			g.label = g.key
		}
		out = append(out, *g)
	}
	return out
}

// prCell renders the PR column for one branch.
func prCell(pr *PRInfo) string {
	if pr == nil {
		return dim.Sprint("#—")
	}
	state := pr.State
	if pr.IsDraft {
		state = "DRAFT"
	}
	label := fmt.Sprintf("#%d %s", pr.Number, state)
	switch state {
	case "OPEN":
		return green.Sprint(label)
	case "MERGED":
		return magenta.Sprint(label)
	case "CLOSED":
		return red.Sprint(label)
	default:
		return dim.Sprint(label)
	}
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test ./... -run 'TestGroupByCommonDir|TestPRCell' -v`
Expected: PASS.

- [ ] **Step 6: Implement `displayPR` orchestration**

Add to `display.go`:

```go
// displayPR renders repos grouped by repository, with a PR column. It fetches
// PRs once per group via gh; failures degrade to a blank PR column.
func displayPR(repos []RepoInfo) {
	groups := groupByCommonDir(repos)

	if _, err := exec.LookPath("gh"); err != nil {
		dim.Println("  gh CLI not found — PR state unavailable (install: https://cli.github.com)")
		fmt.Println()
	}

	cleanCount, dirtyCount := 0, 0
	for gi, g := range groups {
		// One gh call per group; attach PRs by branch. Failure → no PRs.
		if prs, err := ghListPRs(g.repos[0].Path); err == nil {
			prMap := buildPRMap(prs)
			for i := range g.repos {
				if pr, ok := prMap[g.repos[i].Branch]; ok {
					p := pr
					g.repos[i].PR = &p
				}
			}
		}

		bold.Printf("  %s\n", g.label)
		maxName, maxBranch := columnWidths(g.repos)
		for _, r := range g.repos {
			name := bold.Sprintf("    %-*s", maxName, r.Name)
			branch := cyan.Sprintf("%-*s", maxBranch, r.Branch)

			var statusStr string
			if r.Error != "" {
				statusStr = red.Sprint("! error")
			} else if r.IsClean {
				statusStr = green.Sprint("✓ clean")
				cleanCount++
			} else {
				word := "change"
				if r.Changes != 1 {
					word = "changes"
				}
				statusStr = yellow.Sprintf("● %d %s", r.Changes, word)
				dirtyCount++
			}

			syncStr := ""
			if r.Ahead > 0 && r.Behind > 0 {
				syncStr = dim.Sprintf("  ↑%d ↓%d", r.Ahead, r.Behind)
			} else if r.Ahead > 0 {
				syncStr = dim.Sprintf("  ↑%d", r.Ahead)
			} else if r.Behind > 0 {
				syncStr = red.Sprintf("  ↓%d", r.Behind)
			}

			fmt.Printf("%s  %s  %s%s  %s\n", name, branch, statusStr, syncStr, prCell(r.PR))
		}
		if gi < len(groups)-1 {
			fmt.Println()
		}
	}
	printSummary(cleanCount, dirtyCount, 0)
}
```

Add `"os/exec"` to `display.go`'s import block.

- [ ] **Step 7: Wire `displayPR` into `display`**

In `display.go`'s `display` function, change the dispatch:

```go
	if flagPR {
		displayPR(repos)
	} else if flagGroup {
		displayGrouped(repos)
	} else {
		displayFlat(repos)
	}
```

- [ ] **Step 8: Run all tests**

Run: `go test ./... -v`
Expected: PASS. (Build still needs `flagPR` from Task 3; if `go test` fails to compile with `undefined: flagPR`, that is resolved in Task 3 — run `go vet` deferred. To keep this task self-testing, the implementer may add `var flagPR bool` to `main.go` now as part of Step 7's wiring; Task 3 then only adds the flag registration.)

Note to implementer: to make this task compile and its tests run, add `var flagPR bool` to the `var (...)` block in `main.go` as part of this task. Task 3 registers the cobra flag against it.

- [ ] **Step 9: Commit**

```bash
git add display.go pr_test.go main.go
git commit -m "feat: grouped-by-repository display with PR column"
```

---

### Task 3: Flag wiring, README, end-to-end verification

**Files:**
- Modify: `main.go`, `README.md`

**Interfaces:**
- Consumes: `flagPR` var (added in Task 2), `displayPR`.
- Produces: registered `-p/--pr` cobra flag.

- [ ] **Step 1: Register the `--pr` flag**

In `main.go`'s `init()`, add:

```go
	rootCmd.Flags().BoolVarP(&flagPR, "pr", "p", false, "group worktrees by repository and show GitHub PR state (requires gh CLI)")
```

Ensure `var flagPR bool` exists in the `var (...)` block (added in Task 2; if absent, add it).

In `run()`, after the `flagGroup` block, add:

```go
	if flagPR {
		flagURL = true // PR mode needs remote URL for group labels
	}
```

- [ ] **Step 2: Build and verify the binary compiles**

Run: `go build ./...`
Expected: no output, exit 0.

- [ ] **Step 3: Full test suite**

Run: `go test ./...`
Expected: `ok  github.com/itinance/lsgit`.

- [ ] **Step 4: Manual end-to-end check**

Run: `go run . --pr .`
Expected: the current repo appears under a group header (its origin URL), with a PR column showing `#—` for `main` (no PR) or an actual `#NN STATE` if one exists. No crash. If `gh` is unauthenticated, rows show `#—` and the run still succeeds.

Run: `go run . --pr --no-color . | cat`
Expected: plain-text grouped output, PR column present.

- [ ] **Step 5: Update README**

In `README.md`, add `--pr` to the flags/parameters section and add a short "PR view" example to the output reference. Add under the Features list:

```markdown
- Groups worktrees by repository and shows GitHub PR number + state (`-p`, via the `gh` CLI)
```

And in the flags table/section, add a row:

```markdown
| `-p`, `--pr` | Group worktrees by repository and annotate each branch with its GitHub PR number and state. Requires the `gh` CLI; degrades to no PR info when unavailable. |
```

- [ ] **Step 6: Commit**

```bash
git add main.go README.md
git commit -m "feat: wire --pr flag and document PR-grouped worktree view"
```
