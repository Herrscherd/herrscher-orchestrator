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

	text, items := New(mem, "alpha").ContextWithItems(ctx)

	if items != 3 {
		t.Fatalf("items = %d, want 3: the session root, leo and ana; the blank node writes nothing", items)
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

	text, items := NewScoped(mem, "alpha", scope).ContextWithItems(context.Background())

	if strings.Contains(text, "datastore skill") {
		t.Fatalf("a skill node reached the block: %q", text)
	}
	if items != 3 {
		t.Fatalf("items = %d, want 3: the project, economy and the agent; the skill is skipped", items)
	}
}

func TestContextWithItemsCountsPendingResultsOnce(t *testing.T) {
	mem := newFake()
	c := New(mem, "alpha")
	c.pending = []contracts.Node{{Key: "p1", Title: "one", Body: "x"}, {Key: "p2", Title: "two"}}
	ctx := context.Background()

	text, items := c.ContextWithItems(ctx)
	if items != 2 || !strings.Contains(text, "## one") || !strings.Contains(text, "## two") {
		t.Fatalf("pending items = %d in %q, want both pending results counted", items, text)
	}
	if _, again := c.ContextWithItems(ctx); again != 0 {
		t.Fatalf("pending results were counted again after they were delivered: %d", again)
	}
}

func TestContextWithItemsNilMemoryIsZero(t *testing.T) {
	text, items := New(nil, "s").ContextWithItems(context.Background())
	if text != "" || items != 0 {
		t.Fatalf("nil-memory ContextWithItems = %q, %d, want empty and 0", text, items)
	}
}

func TestContextForWithItemsCountsTheRecalledNodes(t *testing.T) {
	mem := newSearchMem(
		contracts.Node{Key: "a", Title: "first", Body: "the answer"},
		contracts.Node{Key: "b", Title: "second", Body: "more"},
		contracts.Node{Key: "c", Title: "third"},
	)
	c, _ := messageCurator(mem)

	text, items := c.ContextForWithItems(context.Background(), "question", 1000)

	if items != 3 || !strings.Contains(text, "## third") {
		t.Fatalf("items = %d in %q, want the three recalled nodes", items, text)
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

	_, items := c.ContextForWithItems(context.Background(), "question", 1000)

	if items != 1 {
		t.Fatalf("items = %d, want 1: the blank node writes no line", items)
	}
}

func TestContextForWithItemsDoesNotCountANodeCutAtItsLastLine(t *testing.T) {
	mem := newSearchMem(contracts.Node{Key: "a", Title: "t", Body: "one\ntwo\nthree"})
	c, _ := messageCurator(mem)
	limit := capFor(c, "## t\none\ntwo", 3)

	text, items := c.ContextForWithItems(context.Background(), "question", limit)

	if !strings.Contains(text, "two") || strings.Contains(text, "three") {
		t.Fatalf("setup: want the node cut after two lines, got %q", text)
	}
	if items != 0 {
		t.Fatalf("items = %d, want 0: the only node is cut and does not count", items)
	}
}

func TestContextForWithItemsCountsOnlyTheNodesKeptWithinTheCap(t *testing.T) {
	first := contracts.Node{Key: "a", Title: "first", Body: "the answer"}
	second := contracts.Node{Key: "b", Title: "second", Body: strings.Repeat("x", 200)}
	mem := newSearchMem(first, second)
	c, _ := messageCurator(mem)

	text, items := c.ContextForWithItems(context.Background(), "question", capFor(c, "## first\nthe answer", 3))

	if strings.Contains(text, "second") {
		t.Fatalf("setup: the second node should be cut, got %q", text)
	}
	if items != 1 {
		t.Fatalf("items = %d, want 1: only the first node is whole", items)
	}
}

func TestContextForWithItemsCountsPendingResultsKeptWithinTheCap(t *testing.T) {
	c, _ := messageCurator(newSearchMem())
	c.pending = []contracts.Node{
		{Key: "p1", Title: "one", Body: "x"},
		{Key: "p2", Title: "two", Body: strings.Repeat("y", 200)},
	}

	text, items := c.ContextForWithItems(context.Background(), "question", capFor(c, pendingHeading+"## one\nx", 3))

	if strings.Contains(text, "## two") {
		t.Fatalf("setup: the second pending result should be cut, got %q", text)
	}
	if items != 1 {
		t.Fatalf("items = %d, want 1: only the first pending result is whole", items)
	}
}

func TestContextForWithItemsNilMemoryOrBlankMessageIsZero(t *testing.T) {
	ctx := context.Background()
	if text, items := New(nil, "s").ContextForWithItems(ctx, "question", 100); text != "" || items != 0 {
		t.Fatalf("nil-memory ContextForWithItems = %q, %d, want empty and 0", text, items)
	}
	c, _ := messageCurator(newSearchMem(contracts.Node{Key: "a", Title: "first"}))
	if text, items := c.ContextForWithItems(ctx, "   ", 100); text != "" || items != 0 {
		t.Fatalf("blank-message ContextForWithItems = %q, %d, want empty and 0", text, items)
	}
}
