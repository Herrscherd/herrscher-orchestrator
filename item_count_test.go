package orchestrator

import (
	"context"
	"strings"
	"testing"

	"github.com/Herrscherd/herrscher-contracts/memory"
)

func TestContextWithItemsCountsEachWrittenNode(t *testing.T) {
	mem := newFake()
	mem.nodes["sessions/alpha"] = memory.Node{
		Key: "sessions/alpha", Title: "session alpha", Body: "- a: hi → yo",
		Links: []memory.Link{{To: "people/leo"}, {To: "people/ana"}, {To: "people/empty"}},
	}
	mem.nodes["people/leo"] = memory.Node{Key: "people/leo", Title: "leo", Body: "the lead"}
	mem.nodes["people/ana"] = memory.Node{Key: "people/ana", Title: "ana", Body: "the designer"}
	mem.nodes["people/empty"] = memory.Node{Key: "people/empty", Title: "", Body: "  "}
	ctx := context.Background()

	text, nodes := New(mem, "alpha").ContextWithItems(ctx)

	if len(nodes) != 3 {
		t.Fatalf("nodes = %d, want 3: the session root, leo and ana; the blank node writes nothing", len(nodes))
	}
	if !strings.Contains(text, "## leo\nthe lead\n") || !strings.Contains(text, "## ana\nthe designer\n") {
		t.Fatalf("leo and ana are not written in %q", text)
	}
}

func TestContextWithItemsSkipsTheSkillNodes(t *testing.T) {
	mem := newFake()
	mem.nodes["projects/game"] = memory.Node{
		Key: "projects/game", Kind: memory.KindProject, Title: "game",
		Links: []memory.Link{{To: "facts/eco"}},
	}
	mem.nodes["facts/eco"] = memory.Node{Key: "facts/eco", Title: "economy", Body: "DataStore Purchases"}
	mem.nodes["agents/scripter"] = memory.Node{
		Key: "agents/scripter", Kind: memory.KindAgent, Title: "scripter",
		Links: []memory.Link{{To: "skills/ds"}},
	}
	mem.nodes["skills/ds"] = memory.Node{Key: "skills/ds", Kind: memory.KindSkill, Title: "datastore skill", Body: "retry + session lock"}
	scope := memory.Scope{Project: "projects/game", Agent: "agents/scripter"}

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
	c.pending = []memory.Node{{Key: "p1", Title: "one", Body: "x"}, {Key: "p2", Title: "two"}}
	ctx := context.Background()

	text, nodes := c.ContextWithItems(ctx)
	if len(nodes) != 2 || !strings.Contains(text, "## one") || !strings.Contains(text, "## two") {
		t.Fatalf("pending nodes = %d in %q, want both pending results counted", len(nodes), text)
	}
	if _, again := c.ContextWithItems(ctx); len(again) != 0 {
		t.Fatalf("pending results were counted again after they were delivered: %d", len(again))
	}
}

func TestContextWithItemsWritesANodeOnceAcrossTheScopeSessionAndPending(t *testing.T) {
	mem := newFake()
	mem.nodes["projects/game"] = memory.Node{Key: "projects/game", Kind: memory.KindProject, Title: "game", Body: "the rules"}
	mem.nodes["sessions/alpha"] = memory.Node{Key: "sessions/alpha", Title: "session alpha", Links: []memory.Link{{To: "projects/game"}}}
	c := NewScoped(mem, "alpha", memory.Scope{Project: "projects/game"})
	c.pending = []memory.Node{mem.nodes["projects/game"]}

	text, nodes := c.ContextWithItems(context.Background())

	if strings.Count(text, "## game") != 1 || strings.Count(text, "the rules") != 1 {
		t.Fatalf("project node written more than once in %q", text)
	}
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2: the session and the project once", len(nodes))
	}
}

func TestContextForWritesANodeOnceWhenThePendingResultsAndTheSearchBothReturnIt(t *testing.T) {
	pending := memory.Node{Key: "p", Title: "pending", Body: "the result"}
	other := memory.Node{Key: "q", Title: "other", Body: "more"}
	mem := newSearchMem(pending, other)
	c, _ := messageCurator(mem)
	c.React(context.Background(), "<recall>question</recall> <recall>question</recall>")

	text, nodes := c.ContextForWithItems(context.Background(), "question", 1000)

	if strings.Count(text, "## pending") != 1 || strings.Count(text, "## other") != 1 {
		t.Fatalf("recalled nodes written more than once in %q", text)
	}
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2: the pending node once and other", len(nodes))
	}
}

func TestContextForWritesASearchHitReturnedTwiceOnce(t *testing.T) {
	hit := memory.Node{Key: "k", Title: "deploy", Body: "use the staging key"}
	c, _ := messageCurator(newSearchMem(hit, hit))

	text, nodes := c.ContextForWithItems(context.Background(), "question", 1000)

	if strings.Count(text, "## deploy") != 1 || len(nodes) != 1 {
		t.Fatalf("search hit returned twice written %d times and counted %d, want 1 and 1, in %q", strings.Count(text, "## deploy"), len(nodes), text)
	}
}

func TestContextForDropsThePendingDuplicateBeforeBudgetingTheSearchHits(t *testing.T) {
	const maxTokens = 400
	pending := memory.Node{Key: "p", Body: "fact"}
	probe, _ := messageCurator(nil)
	room := maxTokens*bytesPerToken - len(probe.renderFrame("", "fact\n")) - len(digestSeparator)
	searchBody := strings.Repeat("s", room)
	c, _ := messageCurator(newSearchMem(pending, memory.Node{Key: "s", Body: searchBody}))
	c.pending = []memory.Node{pending}

	text, nodes := c.ContextForWithItems(context.Background(), "question", maxTokens)

	if !strings.Contains(text, searchBody) || strings.Count(text, "\nfact\n") != 1 || len(nodes) != 2 {
		t.Fatalf("search hit that fits once the pending duplicate is dropped was cut: %d nodes, in %q", len(nodes), text)
	}
}

func TestContextForWithItemsSkipsABlankNode(t *testing.T) {
	mem := newSearchMem(
		memory.Node{Key: "a", Title: "first", Body: "the answer"},
		memory.Node{Key: "e", Title: "", Body: " \n "},
	)
	c, _ := messageCurator(mem)

	_, nodes := c.ContextForWithItems(context.Background(), "question", 1000)

	if len(nodes) != 1 {
		t.Fatalf("nodes = %d, want 1: the blank node writes no line", len(nodes))
	}
}

func TestContextForWithItemsIsZeroExactlyWhenTheTextIsEmpty(t *testing.T) {
	for maxTokens := range 120 {
		mem := newSearchMem(
			memory.Node{Key: "a", Title: "first", Body: "the answer\nover two lines"},
			memory.Node{Key: "b", Title: "second", Body: strings.Repeat("x", 200)},
		)
		c, _ := messageCurator(mem)
		c.pending = []memory.Node{{Key: "p", Title: "pending", Body: "result"}}

		text, nodes := c.ContextForWithItems(context.Background(), "question", maxTokens)

		if (text == "") != (len(nodes) == 0) {
			t.Fatalf("cap %d tokens: text %q with %d nodes, want 0 nodes exactly when the text is empty", maxTokens, text, len(nodes))
		}
	}
}
