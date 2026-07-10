package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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

// rowWidths carries the per-listing (or per-group) column widths used to keep
// trailing columns aligned. status and pr are 0 when no padding is needed
// (i.e. no column follows that segment), so no trailing whitespace is ever
// introduced when neither --pr nor --time is active.
type rowWidths struct {
	name   int
	branch int
	status int // visible width of the status+sync segment across the listing/group
	pr     int // visible width of the PR cell across the listing/group (only used when time follows it)
}

// statusSyncPlain returns the uncolored status+sync text for a repo, used to
// measure visible width (rune count, not byte length — color escape codes
// and multi-byte marker runes like ✓/● both corrupt a plain len() count).
func statusSyncPlain(r RepoInfo) string {
	var status string
	if r.Error != "" {
		status = "! error"
	} else if r.IsClean {
		status = "✓ clean"
	} else {
		word := "change"
		if r.Changes != 1 {
			word = "changes"
		}
		status = fmt.Sprintf("● %d %s", r.Changes, word)
	}

	sync := ""
	if r.Ahead > 0 && r.Behind > 0 {
		sync = fmt.Sprintf("  ↑%d ↓%d", r.Ahead, r.Behind)
	} else if r.Ahead > 0 {
		sync = fmt.Sprintf("  ↑%d", r.Ahead)
	} else if r.Behind > 0 {
		sync = fmt.Sprintf("  ↓%d", r.Behind)
	}
	return status + sync
}

// statusSyncColored renders the same status+sync segment as statusSyncPlain,
// but with color, and bumps cleanCount/dirtyCount as a side effect.
func statusSyncColored(r RepoInfo, cleanCount, dirtyCount *int) string {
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
	return statusStr + syncStr
}

// statusWidth returns the max visible width of the status+sync segment
// across a listing/group, used to pad rows so a trailing PR/time column lines up.
func statusWidth(repos []RepoInfo) int {
	w := 0
	for _, r := range repos {
		if !r.IsRepo {
			continue
		}
		if n := utf8.RuneCountInString(statusSyncPlain(r)); n > w {
			w = n
		}
	}
	return w
}

// prColWidth returns the max visible width of the PR cell across a group,
// used to pad rows so a trailing time column lines up.
func prColWidth(repos []RepoInfo) int {
	w := 0
	for _, r := range repos {
		if !r.IsRepo {
			continue
		}
		if n := utf8.RuneCountInString(prCellPlain(r.PR)); n > w {
			w = n
		}
	}
	return w
}

// renderRow formats one repo listing row, padding the status+sync (and PR,
// when a time column follows it) segments with plain spaces so trailing
// columns line up. outerIndent is a literal prefix printed before any color
// codes (used by the flat layout); innerIndent is baked inside the bold name
// styling (used by the grouped/PR layouts) — this preserves each layout's
// original byte-for-byte output when no trailing columns are shown.
func renderRow(outerIndent, innerIndent string, r RepoInfo, w rowWidths, showPR, showTime bool, cleanCount, dirtyCount *int) string {
	name := bold.Sprintf("%s%-*s", innerIndent, w.name, r.Name)
	branch := cyan.Sprintf("%-*s", w.branch, r.Branch)
	statusColored := statusSyncColored(r, cleanCount, dirtyCount)

	line := fmt.Sprintf("%s%s  %s  %s", outerIndent, name, branch, statusColored)
	if w.status > 0 {
		if pad := w.status - utf8.RuneCountInString(statusSyncPlain(r)); pad > 0 {
			line += strings.Repeat(" ", pad)
		}
	}
	if showPR {
		line += "  " + prCell(r.PR)
		if w.pr > 0 {
			if pad := w.pr - utf8.RuneCountInString(prCellPlain(r.PR)); pad > 0 {
				line += strings.Repeat(" ", pad)
			}
		}
	}
	if showTime {
		line += "  " + timeCell(r.LastCommitUnix, time.Now())
	}
	return line
}

// repoRow renders one repo line (and optional URL line) into the flat layout.
func repoRow(r RepoInfo, w rowWidths, showURL bool, cleanCount, dirtyCount *int) {
	fmt.Println(renderRow("  ", "", r, w, false, flagTime, cleanCount, dirtyCount))
	if showURL && r.RemoteURL != "" {
		fmt.Printf("  %s  %s\n", strings.Repeat(" ", w.name), dim.Sprint(r.RemoteURL))
	}
}

func displayFlat(repos []RepoInfo) {
	maxName, maxBranch := columnWidths(repos)
	cleanCount, dirtyCount, nonRepoCount := 0, 0, 0

	statusW := 0
	if flagTime {
		statusW = statusWidth(repos)
	}
	w := rowWidths{name: maxName, branch: maxBranch, status: statusW}

	for _, r := range repos {
		if !r.IsRepo {
			nonRepoCount++
			if flagAll {
				fmt.Printf("  %-*s  %s\n", maxName, r.Name, dim.Sprint("—"))
			}
			continue
		}
		repoRow(r, w, flagURL, &cleanCount, &dirtyCount)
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
		statusW := 0
		if flagTime {
			statusW = statusWidth(g.repos)
		}
		w := rowWidths{name: maxName, branch: maxBranch, status: statusW}
		for _, r := range g.repos {
			fmt.Println(renderRow("", "    ", r, w, false, flagTime, &cleanCount, &dirtyCount))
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

// prCellPlain returns the uncolored text of the PR cell, used to measure its
// visible width for column alignment.
func prCellPlain(pr *PRInfo) string {
	if pr == nil {
		return "#—"
	}
	state := pr.State
	if pr.IsDraft {
		state = "DRAFT"
	}
	return fmt.Sprintf("#%d %s", pr.Number, state)
}

// prCell renders the PR column for one branch.
func prCell(pr *PRInfo) string {
	if pr == nil {
		return dim.Sprint(prCellPlain(pr))
	}
	state := pr.State
	if pr.IsDraft {
		state = "DRAFT"
	}
	label := prCellPlain(pr)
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

const (
	prFetchConcurrency = 8
	prFetchTimeout     = 10 * time.Second
)

// fetchPRsForGroups fetches each group's PR list concurrently, mirroring the
// bounded-worker-pool pattern in scanRel (goroutines + sync.WaitGroup, capped
// concurrency). Each gh call is bounded by prFetchTimeout via
// exec.CommandContext, so a stalled call cannot hang the tool. A timed-out or
// failed fetch simply leaves that group's repos without PR data (rendered as "#—").
func fetchPRsForGroups(groups []repoGroup) {
	sem := make(chan struct{}, prFetchConcurrency)
	var wg sync.WaitGroup

	for gi := range groups {
		wg.Add(1)
		sem <- struct{}{}
		go func(g *repoGroup) {
			defer wg.Done()
			defer func() { <-sem }()

			ctx, cancel := context.WithTimeout(context.Background(), prFetchTimeout)
			defer cancel()

			prs, err := ghListPRs(ctx, g.repos[0].Path)
			if err != nil {
				return
			}
			prMap := buildPRMap(prs)
			for i := range g.repos {
				if pr, ok := prMap[g.repos[i].Branch]; ok {
					p := pr
					g.repos[i].PR = &p
				}
			}
		}(&groups[gi])
	}
	wg.Wait()
}

// displayPR renders repos grouped by repository, with a PR column. All
// groups' PRs are fetched concurrently up front (see fetchPRsForGroups);
// rendering itself stays sequential. Failures/timeouts degrade to a blank PR column.
func displayPR(repos []RepoInfo) {
	groups := groupByCommonDir(repos)

	if _, err := exec.LookPath("gh"); err != nil {
		dim.Println("  gh CLI not found — PR state unavailable (install: https://cli.github.com)")
		fmt.Println()
	} else {
		fetchPRsForGroups(groups)
	}

	cleanCount, dirtyCount := 0, 0
	for gi, g := range groups {
		bold.Printf("  %s\n", g.label)
		maxName, maxBranch := columnWidths(g.repos)
		statusW := statusWidth(g.repos)
		prW := 0
		if flagTime {
			prW = prColWidth(g.repos)
		}
		w := rowWidths{name: maxName, branch: maxBranch, status: statusW, pr: prW}
		for _, r := range g.repos {
			fmt.Println(renderRow("", "    ", r, w, true, flagTime, &cleanCount, &dirtyCount))
		}
		if gi < len(groups)-1 {
			fmt.Println()
		}
	}
	printSummary(cleanCount, dirtyCount, 0)
}
