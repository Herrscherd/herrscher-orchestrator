package orchestrator

import (
	"context"
	"testing"

	contracts "github.com/Herrscherd/herrscher-contracts"
	"github.com/Herrscherd/herrscher-contracts/memory"
	"github.com/Herrscherd/herrscher-contracts/plugin"
)

func buildOrch(t *testing.T, settings map[string]string) memory.Orchestrator {
	t.Helper()
	var build func(context.Context, contracts.PluginConfig, memory.Memory) (memory.Orchestrator, error)
	plugins := plugin.Default.Orchestrators()
	for i := range plugins {
		if plugins[i].Manifest.Kind == "basic" {
			build = plugins[i].Orchestrator
			break
		}
	}
	if build == nil {
		t.Fatal("basic orchestrator not registered")
	}
	orch, err := build(context.Background(), contracts.PluginConfig{Settings: settings}, newRec())
	if err != nil {
		t.Fatalf("build orchestrator: %v", err)
	}
	return orch
}

func TestRegisterBuildsLearnerWhenExtractorRegistered(t *testing.T) {
	RegisterExtractor("test-ex", &fakeExtractor{})
	orch := buildOrch(t, map[string]string{"session": "alpha", "memory.extractor": "test-ex"})
	if _, ok := orch.(*Learner); !ok {
		t.Fatalf("expected *Learner when an extractor is registered, got %T", orch)
	}
}

func TestRegisterFallsBackToCuratorWithoutExtractor(t *testing.T) {
	orch := buildOrch(t, map[string]string{"session": "alpha"})
	if _, ok := orch.(*Curator); !ok {
		t.Fatalf("expected plain *Curator with no extractor, got %T", orch)
	}
}

func TestRegisterIgnoresUnknownExtractorName(t *testing.T) {
	orch := buildOrch(t, map[string]string{"session": "alpha", "memory.extractor": "does-not-exist"})
	if _, ok := orch.(*Curator); !ok {
		t.Fatalf("expected *Curator for an unregistered extractor name, got %T", orch)
	}
}

func TestTheDefaultExtractorIsTheFirstRegisteredByName(t *testing.T) {
	saved := extractors
	t.Cleanup(func() { extractors = saved })
	extractors = make(map[string]Extractor)
	if got := lookupExtractor(DefaultExtractor); got != nil {
		t.Fatalf("default extractor = %v, want none when none is registered", got)
	}
	first, second := &fakeExtractor{}, &fakeExtractor{}
	RegisterExtractor("b", second)
	RegisterExtractor("a", first)
	if got := lookupExtractor(DefaultExtractor); got != Extractor(first) {
		t.Fatal("the default extractor is not the first by name")
	}
	if got := lookupExtractor("unknown"); got != nil {
		t.Fatalf("unknown extractor = %v, want none", got)
	}
}
