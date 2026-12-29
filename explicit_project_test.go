package orchestrator

import (
	"context"
	"strings"
	"testing"

	contracts "github.com/Herrscherd/herrscher-contracts"
	"github.com/Herrscherd/herrscher-contracts/memory"
)

func TestExplicitProjectConsolidationWritesNothingUnderProject(t *testing.T) {
	mem := newRec()
	scope := memory.Scope{Project: "projects/game", Agent: "agents/scripter"}
	l := NewLearner(mem, "alpha", scope, &fakeExtractor{}, "", 1)
	l.SetExplicitProject(true)

	if err := l.Observe(context.Background(), contracts.Prompt{Author: "shan", Content: "ajoute DataStore"}, "noté"); err != nil {
		t.Fatalf("Observe: %v", err)
	}
	for _, link := range mem.links {
		if link[0] == "projects/game" {
			t.Fatalf("consolidation filed %s under the project: %+v", link[1], link)
		}
	}
	for key := range mem.nodes {
		if strings.HasPrefix(key, "projects/game") {
			t.Fatalf("consolidation wrote a node under the project key: %s", key)
		}
	}
	if !mem.hasLink("sessions/alpha", "facts/eco") {
		t.Fatalf("shared fact not filed under the session: %+v", mem.links)
	}
	if !mem.hasLink("agents/scripter", "skills/ds") {
		t.Fatalf("private skill not filed under the agent: %+v", mem.links)
	}
}

func TestExplicitProjectStillRecallsProjectMemory(t *testing.T) {
	mem := newRec()
	mem.nodes["projects/game"] = memory.Node{Key: "projects/game", Title: "règles du jeu", Body: "DataStore interdit côté client"}
	l := NewLearner(mem, "alpha", memory.Scope{Project: "projects/game"}, &fakeExtractor{}, "", 0)
	l.SetExplicitProject(true)

	if got := l.Context(context.Background()); !strings.Contains(got, "DataStore interdit côté client") {
		t.Fatalf("project memory not recalled under explicit mode: %q", got)
	}
}

func TestConsolidationStillFilesUnderProjectWithoutExplicitSetting(t *testing.T) {
	mem := newRec()
	scope := memory.Scope{Project: "projects/game", Agent: "agents/scripter"}
	l := NewLearner(mem, "alpha", scope, &fakeExtractor{}, "", 1)

	if err := l.Observe(context.Background(), contracts.Prompt{Author: "shan", Content: "ajoute DataStore"}, "noté"); err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if !mem.hasLink("projects/game", "facts/eco") {
		t.Fatalf("without the setting, the fact must still be filed under the project: %+v", mem.links)
	}
	if !mem.hasLink("agents/scripter", "skills/ds") {
		t.Fatalf("without the setting, the skill must still be filed under the agent: %+v", mem.links)
	}
}

func TestExplicitProjectDisablesPromoteAndMerge(t *testing.T) {
	t.Run("promote", func(t *testing.T) {
		mem := &mergeMem{nodes: []memory.Node{promoNode("agents/a/skills/x", memory.StateActive, 20)}}
		l := promoteLearner(mem, 10)
		l.SetExplicitProject(true)
		if err := l.Promote(context.Background()); err != nil {
			t.Fatalf("Promote: %v", err)
		}
		if len(mem.records) != 0 || len(mem.links) != 0 {
			t.Fatalf("explicit mode must not promote into the project; got %d records %d links", len(mem.records), len(mem.links))
		}
	})
	t.Run("merge", func(t *testing.T) {
		mem := &mergeMem{nodes: []memory.Node{stale("facts/a", "d"), stale("facts/b", "d")}}
		f := &fakeMerger{result: []Umbrella{{
			Node:   memory.Node{Key: "facts/umbrella", Body: "fused"},
			Merged: []string{"facts/a", "facts/b"},
		}}}
		l := learnerWith(mem, f, 2, 40)
		l.SetExplicitProject(true)
		if err := l.Merge(context.Background()); err != nil {
			t.Fatalf("Merge: %v", err)
		}
		if len(f.calls) != 0 || len(mem.records) != 0 {
			t.Fatalf("explicit mode must not merge into the project; got %d calls %d records", len(f.calls), len(mem.records))
		}
	})
}

func explicitFlagOf(t *testing.T, orch memory.Orchestrator) bool {
	t.Helper()
	switch o := orch.(type) {
	case *Learner:
		return o.explicitProject
	case *Curator:
		return o.explicitProject
	}
	t.Fatalf("unexpected orchestrator %T", orch)
	return false
}

func TestProjectExplicitSettingIsReadFromConfig(t *testing.T) {
	RegisterExtractor("test-ex", &fakeExtractor{})
	cases := []struct {
		name     string
		settings map[string]string
		want     bool
	}{
		{"learner with the setting on", map[string]string{"memory.extractor": "test-ex", "memory.project-explicit": "true"}, true},
		{"learner without the setting", map[string]string{"memory.extractor": "test-ex"}, false},
		{"curator with the setting on", map[string]string{"memory.project-explicit": "true"}, true},
		{"curator with the setting off", map[string]string{"memory.project-explicit": "false"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := map[string]string{"session": "alpha", "memory.project": "game"}
			for key, value := range tc.settings {
				settings[key] = value
			}
			if got := explicitFlagOf(t, buildOrch(t, settings)); got != tc.want {
				t.Fatalf("explicit flag = %v, want %v", got, tc.want)
			}
		})
	}
}
