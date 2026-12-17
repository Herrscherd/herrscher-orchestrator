package orchestrator

import (
	"context"
	"strings"
	"testing"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

func TestContextWithItemsCountsEachWrittenNode(t *testing.T) {
	mem := newFake()
	mem.nodes["sessions/alpha"] = contracts.Node{
		Key: "sessions/alpha", Title: "session alpha", Body: "- a: hi → yo",
		Links: []contracts.Link{{To: "people/leo"}, {To: "people/ana"}, {To: "people/empty"}},
	}
	mem.nodes["people/leo"] = contracts.Node{Key: "people/leo", Title: "leo", Body: "the lead"}
	mem.nodes["people/ana"] = contracts.Node{Key: "people/ana", Title: "ana", Body: "the designer"}
	mem.nodes["people/empty"] = contracts.Node{Key: "people/empty", Title: "", Body: "  "}
	ctx := context.Background()

	text, nodes := New(mem, "alpha").ContextWithItems(ctx)

	if len(nodes) != 3 {
		t.Fatalf("nodes = %d, want 3: the session root, leo and ana; the blank node writes nothing", len(nodes))
	}
	if want := New(mem, "alpha").Context(ctx); text != want {
		t.Fatalf("ContextWithItems text = %q, want the Context text %q", text, want)
	}
}

func TestContextWithItemsSkipsTheSkillNodes(t *testing.T) {
	mem := newFake()
	mem.nodes["projects/game"] = contracts.Node{
		Key: "projects/game", Kind: contracts.KindProject, Title: "game",
		Links: []contracts.Link{{To: "facts/eco"}},
	}
	mem.nodes["facts/eco"] = contracts.Node{Key: "facts/eco", Title: "economy", Body: "DataStore Purchases"}
	mem.nodes["agents/scripter"] = contracts.Node{
		Key: "agents/scripter", Kind: contracts.KindAgent, Title: "scripter",
		Links: []contracts.Link{{To: "skills/ds"}},
	}
	mem.nodes["skills/ds"] = contracts.Node{Key: "skills/ds", Kind: contracts.KindSkill, Title: "datastore skill", Body: "retry + session lock"}
	scope := contracts.MemoryScope{Project: "projects/game", Agent: "agents/scripter"}

	text, nodes := NewScoped(mem, "alpha", scope).ContextWithItems(context.Background())

	if strings.Contains(text, "datastore skill") {
		t.Fatalf("a skill node reached the block: %q", text)
	}
	if len(nodes) != 3 {
		t.Fatalf("nodes = %d, want 3: the project, economy and the agent; the skill is skipped", len(nodes))
	}
}

func TestContextWithItemsCountsPendingResultsOnce(t *testing.T) {
	mem := newFake()
	c := New(mem, "alpha")
	c.pending = []contracts.Node{{Key: "p1", Title: "one", Body: "x"}, {Key: "p2", Title: "two"}}
	ctx := context.Background()

	text, nodes := c.ContextWithItems(ctx)
	if len(nodes) != 2 || !strings.Contains(text, "## one") || !strings.Contains(text, "## two") {
		t.Fatalf("pending nodes = %d in %q, want both pending results counted", len(nodes), text)
	}
	if _, again := c.ContextWithItems(ctx); len(again) != 0 {
		t.Fatalf("pending results were counted again after they were delivered: %d", len(again))
	}
}

func TestContextWithItemsNilMemoryIsZero(t *testing.T) {
	text, nodes := New(nil, "s").ContextWithItems(context.Background())
	if text != "" || len(nodes) != 0 {
		t.Fatalf("nil-memory ContextWithItems = %q, %d, want empty and 0", text, len(nodes))
	}
}

func TestContextForWithItemsCountsTheRecalledNodes(t *testing.T) {
	mem := newSearchMem(
		contracts.Node{Key: "a", Title: "first", Body: "the answer"},
		contracts.Node{Key: "b", Title: "second", Body: "more"},
		contracts.Node{Key: "c", Title: "third"},
	)
	c, _ := messageCurator(mem)

	text, nodes := c.ContextForWithItems(context.Background(), "question", 1000)

	if len(nodes) != 3 || !strings.Contains(text, "## third") {
		t.Fatalf("nodes = %d in %q, want the three recalled nodes", len(nodes), text)
	}
	if want := c.ContextFor(context.Background(), "question", 1000); text != want {
		t.Fatalf("ContextForWithItems text = %q, want the ContextFor text %q", text, want)
	}
}

func TestContextForWithItemsSkipsABlankNode(t *testing.T) {
	mem := newSearchMem(
		contracts.Node{Key: "a", Title: "first", Body: "the answer"},
		contracts.Node{Key: "e", Title: "", Body: " \n "},
	)
	c, _ := messageCurator(mem)

	_, nodes := c.ContextForWithItems(context.Background(), "question", 1000)

	if len(nodes) != 1 {
		t.Fatalf("nodes = %d, want 1: the blank node writes no line", len(nodes))
	}
}

func TestContextForWithItemsDoesNotCountANodeCutAtItsLastLine(t *testing.T) {
	mem := newSearchMem(contracts.Node{Key: "a", Title: "t", Body: "one\ntwo\nthree"})
	c, _ := messageCurator(mem)
	limit := capFor(c, "## t\none\ntwo", 3)

	text, nodes := c.ContextForWithItems(context.Background(), "question", limit)

	if !strings.Contains(text, "two") || strings.Contains(text, "three") {
		t.Fatalf("setup: want the node cut after two lines, got %q", text)
	}
	if len(nodes) != 0 {
		t.Fatalf("nodes = %d, want 0: the only node is cut and does not count", len(nodes))
	}
}

func TestContextForWithItemsCountsOnlyTheNodesKeptWithinTheCap(t *testing.T) {
	first := contracts.Node{Key: "a", Title: "first", Body: "the answer"}
	second := contracts.Node{Key: "b", Title: "second", Body: strings.Repeat("x", 200)}
	mem := newSearchMem(first, second)
	c, _ := messageCurator(mem)

	text, nodes := c.ContextForWithItems(context.Background(), "question", capFor(c, "## first\nthe answer", 3))

	if strings.Contains(text, "second") {
		t.Fatalf("setup: the second node should be cut, got %q", text)
	}
	if len(nodes) != 1 {
		t.Fatalf("nodes = %d, want 1: only the first node is whole", len(nodes))
	}
}

func TestContextForWithItemsCountsPendingResultsKeptWithinTheCap(t *testing.T) {
	c, _ := messageCurator(newSearchMem())
	c.pending = []contracts.Node{
		{Key: "p1", Title: "one", Body: "x"},
		{Key: "p2", Title: "two", Body: strings.Repeat("y", 200)},
	}

	text, nodes := c.ContextForWithItems(context.Background(), "question", capFor(c, pendingHeading+"## one\nx", 3))

	if strings.Contains(text, "## two") {
		t.Fatalf("setup: the second pending result should be cut, got %q", text)
	}
	if len(nodes) != 1 {
		t.Fatalf("nodes = %d, want 1: only the first pending result is whole", len(nodes))
	}
}

func TestContextForWithItemsNilMemoryOrBlankMessageIsZero(t *testing.T) {
	ctx := context.Background()
	if text, nodes := New(nil, "s").ContextForWithItems(ctx, "question", 100); text != "" || len(nodes) != 0 {
		t.Fatalf("nil-memory ContextForWithItems = %q, %d, want empty and 0", text, len(nodes))
	}
	c, _ := messageCurator(newSearchMem(contracts.Node{Key: "a", Title: "first"}))
	if text, nodes := c.ContextForWithItems(ctx, "   ", 100); text != "" || len(nodes) != 0 {
		t.Fatalf("blank-message ContextForWithItems = %q, %d, want empty and 0", text, len(nodes))
	}
}
