package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RepoInfo holds the git metadata for one directory.
type RepoInfo struct {
	Path           string
	Name           string
	Branch         string
	Changes        int // number of changed/untracked/staged lines from git status --porcelain
	IsClean        bool
	IsRepo         bool
	Ahead          int // commits ahead of upstream
	Behind         int // commits behind upstream
	RemoteURL      string
	CommonDir      string // absolute git common-dir (worktree grouping key)
	PR             *PRInfo
	Error          string
	LastCommitUnix int64 // unix seconds of last commit, 0 if unknown
}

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

// scan returns RepoInfo entries for all git repos found under root.
// Depth is the current recursion depth; flagDepth is the cap (0 = unlimited).
// relBase is the path prefix accumulated so far relative to the original scan root.
func scan(root string, depth int) []RepoInfo {
	return scanRel(root, depth, "")
}

func scanRel(root string, depth int, relBase string) []RepoInfo {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}

	type result struct {
		idx   int
		infos []RepoInfo
	}

	type job struct {
		idx     int
		name    string
		relName string // path relative to the original scan root
		path    string
	}

	var jobs []job
	for i, e := range entries {
		if !e.IsDir() {
			// Follow symlinks: stat the target to see if it's a directory.
			if st, err := os.Stat(filepath.Join(root, e.Name())); err != nil || !st.IsDir() {
				continue
			}
		}
		if strings.HasPrefix(e.Name(), ".") && !flagHidden {
			continue
		}
		rel := e.Name()
		if relBase != "" {
			rel = relBase + "/" + e.Name()
		}
		jobs = append(jobs, job{i, e.Name(), rel, filepath.Join(root, e.Name())})
	}

	resultsCh := make(chan result, len(jobs))
	var wg sync.WaitGroup

	for _, j := range jobs {
		wg.Add(1)
		go func(j job) {
			defer wg.Done()
			var infos []RepoInfo
			if isGitRepo(j.path) {
				if flagFetch {
					_ = gitFetch(j.path)
				}
				info := gitInfo(j.path)
				info.Name = j.relName
				infos = append(infos, info)
				// Always recurse into the repo to find nested repos (e.g. worktrees).
				// Hidden subdirs are only included when -H is active.
				if flagDepth == 0 || depth < flagDepth {
					infos = append(infos, scanRel(j.path, depth+1, j.relName)...)
				}
			} else if worktreePath, ok := resolveWorktreeMetadata(j.path); ok {
				// This is a git worktree metadata dir (inside .git/worktrees/).
				// Report the actual worktree checkout instead.
				if flagFetch {
					_ = gitFetch(worktreePath)
				}
				info := gitInfo(worktreePath)
				info.Name = j.relName
				infos = append(infos, info)
			} else if flagDepth == 0 || depth < flagDepth {
				sub := scanRel(j.path, depth+1, j.relName)
				if len(sub) > 0 {
					infos = sub
				} else if flagAll {
					infos = []RepoInfo{{Path: j.path, Name: j.relName, IsRepo: false}}
				}
			} else if flagAll {
				infos = []RepoInfo{{Path: j.path, Name: j.relName, IsRepo: false}}
			}
			if len(infos) > 0 {
				resultsCh <- result{j.idx, infos}
			}
		}(j)
	}

	wg.Wait()
	close(resultsCh)

	// Collect preserving order
	ordered := make(map[int][]RepoInfo)
	for r := range resultsCh {
		ordered[r.idx] = r.infos
	}

	var out []RepoInfo
	for _, j := range jobs {
		out = append(out, ordered[j.idx]...)
	}
	return out
}

func isGitRepo(path string) bool {
	_, err := os.Stat(filepath.Join(path, ".git"))
	return err == nil
}

// resolveWorktreeMetadata checks if path is a git worktree metadata directory
// (as stored inside .git/worktrees/<name>/). If so, it resolves and returns
// the actual worktree checkout path by reading the "gitdir" file.
func resolveWorktreeMetadata(path string) (string, bool) {
	if _, err := os.Stat(filepath.Join(path, "gitdir")); err != nil {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(path, "HEAD")); err != nil {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(path, "gitdir"))
	if err != nil {
		return "", false
	}
	// gitdir contains a path to <worktree>/.git; the worktree is its parent.
	gitdirPath := strings.TrimSpace(string(data))
	if !filepath.IsAbs(gitdirPath) {
		gitdirPath = filepath.Join(path, gitdirPath)
	}
	worktreePath := filepath.Dir(filepath.Clean(gitdirPath))
	if stat, err := os.Stat(worktreePath); err != nil || !stat.IsDir() {
		return "", false
	}
	return worktreePath, true
}

func gitFetch(path string) error {
	cmd := exec.Command("git", "-C", path, "fetch", "--quiet")
	return cmd.Run()
}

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
// ctx bounds the call with a timeout so a stalled gh invocation cannot hang the tool.
// Note: --limit 300 means repos with more than 300 PRs may miss older ones.
func ghListPRs(ctx context.Context, path string) ([]ghPR, error) {
	cmd := exec.CommandContext(ctx, "gh", "pr", "list", "--state", "all",
		"--json", "number,state,headRefName,isDraft,url", "--limit", "300")
	cmd.Dir = path
	// Bound how long we wait for the process's I/O to close after a kill: if gh (or
	// a wrapper process) leaves an orphaned child holding the output pipe open, don't
	// let that hang the fetch beyond the context timeout.
	cmd.WaitDelay = 2 * time.Second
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

func gitInfo(path string) RepoInfo {
	info := RepoInfo{Path: path, IsRepo: true}

	// Branch
	out, err := exec.Command("git", "-C", path, "branch", "--show-current").Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		// Detached HEAD
		out2, err2 := exec.Command("git", "-C", path, "rev-parse", "--short", "HEAD").Output()
		if err2 == nil {
			info.Branch = "HEAD:" + strings.TrimSpace(string(out2))
		} else {
			info.Branch = "(unknown)"
		}
	} else {
		info.Branch = strings.TrimSpace(string(out))
	}

	// Porcelain status
	out, err = exec.Command("git", "-C", path, "status", "--porcelain").Output()
	if err != nil {
		info.Error = err.Error()
		return info
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	count := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			count++
		}
	}
	info.Changes = count
	info.IsClean = count == 0

	// Ahead/behind tracking branch
	out, err = exec.Command("git", "-C", path, "rev-list", "--left-right", "--count", "@{u}...HEAD").Output()
	if err == nil {
		parts := strings.Fields(strings.TrimSpace(string(out)))
		if len(parts) == 2 {
			fmt.Sscanf(parts[0], "%d", &info.Behind)
			fmt.Sscanf(parts[1], "%d", &info.Ahead)
		}
	}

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

	if flagTime {
		out, err = exec.Command("git", "-C", path, "log", "-1", "--format=%ct").Output()
		if err == nil {
			if ts, e := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); e == nil {
				info.LastCommitUnix = ts
			}
		}
	}

	return info
}

func absolutePath(p string) (string, error) {
	return filepath.Abs(p)
}
