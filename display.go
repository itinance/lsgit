package main

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/fatih/color"
)

var (
	bold    = color.New(color.Bold)
	dim     = color.New(color.Faint)
	cyan    = color.New(color.FgCyan)
	green   = color.New(color.FgGreen, color.Bold)
	yellow  = color.New(color.FgYellow)
	red     = color.New(color.FgRed)
	magenta = color.New(color.FgMagenta)
)

func display(root string, repos []RepoInfo) {
	if flagNoColor {
		color.NoColor = true
	}

	fmt.Println()
	bold.Printf("  %s\n", root)
	fmt.Println()

	if len(repos) == 0 {
		dim.Println("  No git repositories found.")
		fmt.Println()
		return
	}

	if flagPR {
		displayPR(repos)
	} else if flagGroup {
		displayGrouped(repos)
	} else {
		displayFlat(repos)
	}
}

// repoRow renders one repo line (and optional URL line) into the flat layout.
func repoRow(r RepoInfo, maxName, maxBranch int, showURL bool, cleanCount, dirtyCount *int) {
	name := bold.Sprintf("%-*s", maxName, r.Name)
	branch := cyan.Sprintf("%-*s", maxBranch, r.Branch)

	var statusStr string
	if r.Error != "" {
		statusStr = red.Sprint("! error")
	} else if r.IsClean {
		statusStr = green.Sprint("✓ clean")
		*cleanCount++
	} else {
		word := "change"
		if r.Changes != 1 {
			word = "changes"
		}
		statusStr = yellow.Sprintf("● %d %s", r.Changes, word)
		*dirtyCount++
	}

	syncStr := ""
	if r.Ahead > 0 && r.Behind > 0 {
		syncStr = dim.Sprintf("  ↑%d ↓%d", r.Ahead, r.Behind)
	} else if r.Ahead > 0 {
		syncStr = dim.Sprintf("  ↑%d", r.Ahead)
	} else if r.Behind > 0 {
		syncStr = red.Sprintf("  ↓%d", r.Behind)
	}

	timeStr := ""
	if flagTime {
		timeStr = "  " + timeCell(r.LastCommitUnix, time.Now())
	}
	fmt.Printf("  %s  %s  %s%s%s\n", name, branch, statusStr, syncStr, timeStr)
	if showURL && r.RemoteURL != "" {
		fmt.Printf("  %s  %s\n", strings.Repeat(" ", maxName), dim.Sprint(r.RemoteURL))
	}
}

func displayFlat(repos []RepoInfo) {
	maxName, maxBranch := columnWidths(repos)
	cleanCount, dirtyCount, nonRepoCount := 0, 0, 0

	for _, r := range repos {
		if !r.IsRepo {
			nonRepoCount++
			if flagAll {
				fmt.Printf("  %-*s  %s\n", maxName, r.Name, dim.Sprint("—"))
			}
			continue
		}
		repoRow(r, maxName, maxBranch, flagURL, &cleanCount, &dirtyCount)
	}

	printSummary(cleanCount, dirtyCount, nonRepoCount)
}

func displayGrouped(repos []RepoInfo) {
	// Build ordered groups (insertion order = first repo seen with that URL).
	const noRemote = "(no remote)"
	type group struct {
		url   string
		repos []RepoInfo
	}
	var order []string
	groups := map[string]*group{}

	for _, r := range repos {
		if !r.IsRepo {
			continue
		}
		key := r.RemoteURL
		if key == "" {
			key = noRemote
		}
		if _, exists := groups[key]; !exists {
			order = append(order, key)
			groups[key] = &group{url: key}
		}
		groups[key].repos = append(groups[key].repos, r)
	}

	// Column widths scoped per group for tighter alignment.
	cleanCount, dirtyCount := 0, 0

	for i, key := range order {
		g := groups[key]

		// Group header
		if key == noRemote {
			bold.Printf("  %s\n", dim.Sprint(noRemote))
		} else {
			bold.Printf("  %s\n", key)
		}

		maxName, maxBranch := columnWidths(g.repos)
		for _, r := range g.repos {
			// Indent one extra level inside the group
			// We reuse repoRow but wrap the output manually via indent prefix.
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

			timeStr := ""
			if flagTime {
				timeStr = "  " + timeCell(r.LastCommitUnix, time.Now())
			}
			fmt.Printf("%s  %s  %s%s%s\n", name, branch, statusStr, syncStr, timeStr)
		}

		if i < len(order)-1 {
			fmt.Println()
		}
	}

	printSummary(cleanCount, dirtyCount, 0)
}

func columnWidths(repos []RepoInfo) (maxName, maxBranch int) {
	for _, r := range repos {
		if len(r.Name) > maxName {
			maxName = len(r.Name)
		}
		if r.IsRepo && len(r.Branch) > maxBranch {
			maxBranch = len(r.Branch)
		}
	}
	return
}

func printSummary(cleanCount, dirtyCount, nonRepoCount int) {
	fmt.Println()
	repoCount := cleanCount + dirtyCount
	var parts []string
	if cleanCount > 0 {
		parts = append(parts, green.Sprintf("%d clean", cleanCount))
	}
	if dirtyCount > 0 {
		parts = append(parts, yellow.Sprintf("%d dirty", dirtyCount))
	}
	if nonRepoCount > 0 && flagAll {
		parts = append(parts, dim.Sprintf("%d other", nonRepoCount))
	}

	summary := fmt.Sprintf("%d repo", repoCount)
	if repoCount != 1 {
		summary += "s"
	}
	if len(parts) > 0 {
		summary += "  " + strings.Join(parts, "  ")
	}
	fmt.Printf("  %s\n\n", summary)
}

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

// humanizeAge renders the gap between then and now as a short relative string.
func humanizeAge(then, now time.Time) string {
	d := now.Sub(then)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return fmt.Sprintf("%dw ago", int(d.Hours()/(24*7)))
	}
}

// timeCell renders the last-commit column: absolute date + relative age, dimmed.
func timeCell(unix int64, now time.Time) string {
	if unix == 0 {
		return dim.Sprint("—")
	}
	t := time.Unix(unix, 0)
	return dim.Sprintf("%s (%s)", t.Format("2006-01-02"), humanizeAge(t, now))
}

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

			timeStr := ""
			if flagTime {
				timeStr = "  " + timeCell(r.LastCommitUnix, time.Now())
			}
			fmt.Printf("%s  %s  %s%s  %s%s\n", name, branch, statusStr, syncStr, prCell(r.PR), timeStr)
		}
		if gi < len(groups)-1 {
			fmt.Println()
		}
	}
	printSummary(cleanCount, dirtyCount, 0)
}
