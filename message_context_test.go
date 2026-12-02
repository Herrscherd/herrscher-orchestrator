package orchestrator

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

type searchMem struct {
	fakeMem

	queries []contracts.Query
	hits    []contracts.Node
	err     error
}

func (m *searchMem) Search(_ context.Context, query contracts.Query) ([]contracts.Node, error) {
	m.queries = append(m.queries, query)
	return m.hits, m.err
}

func newSearchMem(hits ...contracts.Node) *searchMem {
	return &searchMem{fakeMem: fakeMem{nodes: make(map[string]contracts.Node)}, hits: hits}
}

func messageCurator(mem contracts.Memory) (*Curator, *bytes.Buffer) {
	var logs bytes.Buffer
	c := New(mem, "s")
	c.SetLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	return c, &logs
}

func TestContextForRecallsTheMessage(t *testing.T) {
	mem := newSearchMem(contracts.Node{Key: "k", Title: "deploy", Body: "use the staging key"})
	c, _ := messageCurator(mem)

	c.ContextFor(context.Background(), "  deploy the api ", 300)

	if len(mem.queries) != 1 {
		t.Fatalf("search calls = %d, want 1", len(mem.queries))
	}
	query := mem.queries[0]
	if query.Text != "deploy the api" || !query.Ranked || query.Limit != recallK {
		t.Fatalf("query = %+v, want the trimmed message, ranked, limit %d", query, recallK)
	}
}

func TestContextForKeepsTheMostRelevantFirstWithinTheCap(t *testing.T) {
	first := contracts.Node{Key: "a", Title: "first", Body: "the answer"}
	second := contracts.Node{Key: "b", Title: "second", Body: strings.Repeat("x", 200)}
	mem := newSearchMem(first, second)
	c, _ := messageCurator(mem)

	got := c.ContextFor(context.Background(), "question", 20)

	if got != "## first\nthe answer" {
		t.Fatalf("ContextFor = %q, want only the most relevant node", got)
	}
}

func TestContextForCutsAtALineBoundaryWithinTheCap(t *testing.T) {
	mem := newSearchMem(contracts.Node{Key: "a", Title: "t", Body: "one\ntwo\nthree"})
	c, _ := messageCurator(mem)

	got := c.ContextFor(context.Background(), "question", 3)

	if got != "## t\none\ntwo" {
		t.Fatalf("ContextFor = %q, want the cut at the last whole line", got)
	}
	if est := (len(got) + bytesPerToken - 1) / bytesPerToken; est > 3 {
		t.Fatalf("estimated %d tokens, cap 3", est)
	}
}

func TestContextForNeverSplitsARune(t *testing.T) {
	body := "short\na" + strings.Repeat("é", 40)
	mem := newSearchMem(contracts.Node{Key: "a", Title: "tt", Body: body})
	c, _ := messageCurator(mem)

	got := c.ContextFor(context.Background(), "question", 10)

	if !utf8.ValidString(got) {
		t.Fatalf("ContextFor split a rune: %q", got)
	}
	if got != "## tt\nshort" {
		t.Fatalf("ContextFor = %q, want the cut before the long line", got)
	}
}

func TestContextForEmptyMessageSearchesNothing(t *testing.T) {
	mem := newSearchMem(contracts.Node{Key: "a", Title: "t", Body: "body"})
	c, _ := messageCurator(mem)

	if got := c.ContextFor(context.Background(), " \n\t", 100); got != "" {
		t.Fatalf("blank message ContextFor = %q, want empty", got)
	}
	if len(mem.queries) != 0 {
		t.Fatalf("blank message searched %d times, want 0", len(mem.queries))
	}
}

func TestContextForNonPositiveCapSearchesNothing(t *testing.T) {
	mem := newSearchMem(contracts.Node{Key: "a", Title: "t", Body: "body"})
	c, _ := messageCurator(mem)

	if got := c.ContextFor(context.Background(), "question", 0); got != "" {
		t.Fatalf("zero cap ContextFor = %q, want empty", got)
	}
	if len(mem.queries) != 0 {
		t.Fatalf("zero cap searched %d times, want 0", len(mem.queries))
	}
}

func TestContextForNoHitIsEmptyNotTheDigest(t *testing.T) {
	mem := newSearchMem()
	mem.nodes["sessions/s"] = contracts.Node{Key: "sessions/s", Title: "session", Body: "- earlier turn"}
	c, _ := messageCurator(mem)

	if got := c.ContextFor(context.Background(), "question", 300); got != "" {
		t.Fatalf("no-hit ContextFor = %q, want empty", got)
	}
}

func TestContextForSearchErrorIsLoggedNotReturned(t *testing.T) {
	mem := newSearchMem(contracts.Node{Key: "a", Title: "t", Body: "body"})
	mem.err = errBoom
	c, logs := messageCurator(mem)

	if got := c.ContextFor(context.Background(), "question", 300); got != "" {
		t.Fatalf("failed recall ContextFor = %q, want empty", got)
	}
	if !strings.Contains(logs.String(), "memory: message context failed") {
		t.Fatalf("failed recall not logged: %q", logs.String())
	}
}

func TestContextForNilMemoryIsEmpty(t *testing.T) {
	c, _ := messageCurator(nil)

	if got := c.ContextFor(context.Background(), "question", 300); got != "" {
		t.Fatalf("nil-memory ContextFor = %q, want empty", got)
	}
}
