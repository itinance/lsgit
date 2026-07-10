package main

import (
	"reflect"
	"testing"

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
