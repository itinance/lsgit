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
