package main

import (
	"reflect"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fatih/color"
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

func TestHumanizeAge(t *testing.T) {
	now := time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		then time.Time
		want string
	}{
		{now.Add(-30 * time.Second), "just now"},
		{now.Add(-5 * time.Minute), "5m ago"},
		{now.Add(-3 * time.Hour), "3h ago"},
		{now.Add(-25 * time.Hour), "1d ago"},
		{now.Add(-10 * 24 * time.Hour), "1w ago"},
	}
	for _, c := range cases {
		if got := humanizeAge(c.then, now); got != c.want {
			t.Errorf("humanizeAge(%v) = %q, want %q", c.then, got, c.want)
		}
	}
}

func TestStatusWidth_UsesVisibleRuneCountNotByteLength(t *testing.T) {
	color.NoColor = true
	repos := []RepoInfo{
		{IsRepo: true, IsClean: true},              // plain "✓ clean" -> 7 runes, but ✓ is 3 bytes
		{IsRepo: true, IsClean: false, Changes: 2}, // plain "● 2 changes" -> 11 runes, ● is 3 bytes
		{IsRepo: false, IsClean: true},             // non-repo rows must be ignored
	}
	got := statusWidth(repos)
	want := 11 // "● 2 changes" has 11 runes
	if got != want {
		t.Fatalf("statusWidth = %d, want %d (rune count of %q)", got, want, statusSyncPlain(repos[1]))
	}

	// Sanity: byte length of the multi-byte marker rows must differ from rune count,
	// otherwise this test wouldn't actually exercise the rune-vs-byte distinction.
	plain := statusSyncPlain(repos[1])
	if len(plain) == utf8.RuneCountInString(plain) {
		t.Fatalf("expected byte length to differ from rune count for %q", plain)
	}
}

func TestPRColWidth_UsesVisibleRuneCountNotByteLength(t *testing.T) {
	repos := []RepoInfo{
		{IsRepo: true, PR: nil},                                              // "#—" - em dash is multi-byte
		{IsRepo: true, PR: &PRInfo{Number: 142, State: "OPEN"}},              // "#142 OPEN" -> 9 runes
		{IsRepo: true, PR: &PRInfo{Number: 9, State: "OPEN", IsDraft: true}}, // "#9 DRAFT" -> 8 runes
	}
	got := prColWidth(repos)
	want := 9
	if got != want {
		t.Fatalf("prColWidth = %d, want %d", got, want)
	}

	plain := prCellPlain(repos[0].PR)
	if len(plain) == utf8.RuneCountInString(plain) {
		t.Fatalf("expected byte length to differ from rune count for %q", plain)
	}
}

func TestTimeCell(t *testing.T) {
	color.NoColor = true
	now := time.Date(2026, 7, 10, 12, 0, 0, 0, time.UTC)
	if got := timeCell(0, now); got != "—" {
		t.Errorf("timeCell(0) = %q, want %q", got, "—")
	}
	then := time.Date(2026, 7, 9, 12, 0, 0, 0, time.UTC)
	want := "2026-07-09 (1d ago)"
	if got := timeCell(then.Unix(), now); got != want {
		t.Errorf("timeCell(then) = %q, want %q", got, want)
	}
}
