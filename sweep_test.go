package orchestrator

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Herrscherd/herrscher-contracts/memory"
)

type sweepFakeMem struct {
	nodes  map[string]memory.Node
	writes int
	failOn string
}

func newSweepFakeMem() *sweepFakeMem { return &sweepFakeMem{nodes: make(map[string]memory.Node)} }

func (f *sweepFakeMem) Recall(_ context.Context, key string, _ int) (memory.Subgraph, error) {
	return memory.Subgraph{Root: f.nodes[key]}, nil
}

func (f *sweepFakeMem) Record(_ context.Context, n memory.Node) error {
	if n.Key == f.failOn {
		return errors.New("record failed")
	}
	f.writes++
	f.nodes[n.Key] = n
	return nil
}

func (f *sweepFakeMem) Search(_ context.Context, q memory.Query) ([]memory.Node, error) {
	var out []memory.Node
	for _, n := range f.nodes {
		if n.Meta[memory.MetaState] == memory.StateArchived && !q.IncludeArchived {
			continue
		}
		out = append(out, n)
	}
	return out, nil
}
func (f *sweepFakeMem) Links(_ context.Context, _, _, _ string) error { return nil }
func (f *sweepFakeMem) Unlink(context.Context, string, string) error  { return nil }
func (f *sweepFakeMem) Close() error                                  { return nil }

func seed(f *sweepFakeMem, key string, ageDays int, now time.Time) {
	f.nodes[key] = memory.Node{Key: key, Meta: map[string]string{
		memory.MetaLastSeen: now.Add(-time.Duration(ageDays) * 24 * time.Hour).Format(time.RFC3339),
	}}
}

func TestSweepTransitions(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	seed(f, "fresh", 1, now)
	seed(f, "old", 45, now)
	seed(f, "ancient", 200, now)

	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	if err := c.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"old": memory.StateStale, "ancient": memory.StateArchived}
	for k, w := range want {
		if got := f.nodes[k].Meta[memory.MetaState]; got != w {
			t.Fatalf("%s state = %q, want %q", k, got, w)
		}
	}
	if got := f.nodes["fresh"].Meta[memory.MetaState]; got != "" {
		t.Fatalf("fresh state = %q, want unwritten (no churn)", got)
	}
}

func TestSweepSkipsReportNodes(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	f.nodes["reports/old"] = memory.Node{Key: "reports/old", Kind: ReportKind, Meta: map[string]string{
		memory.MetaLastSeen: now.Add(-200 * 24 * time.Hour).Format(time.RFC3339),
	}}
	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	if err := c.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.nodes["reports/old"].Meta[memory.MetaState]; got != "" {
		t.Fatalf("report node was swept to %q, want left untouched", got)
	}
	if len(c.transitions) != 0 {
		t.Fatalf("sweeping a report appended %d transitions, want 0", len(c.transitions))
	}
}

func TestSweepNoChurn(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	seed(f, "fresh", 1, now)
	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	if err := c.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.writes != 0 {
		t.Fatalf("unchanged node rewritten: writes=%d", f.writes)
	}
}

func TestSweepContinuesPastRecordError(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	seed(f, "bad", 45, now)
	seed(f, "ancient", 200, now)
	f.failOn = "bad"

	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	err := c.Sweep(context.Background())
	if err == nil {
		t.Fatal("expected the failing node's error to be returned")
	}
	if got := f.nodes["ancient"].Meta[memory.MetaState]; got != memory.StateArchived {
		t.Fatalf("node after the failing one was skipped: ancient state = %q", got)
	}
}

func TestSweepReactivation(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	f.nodes["r"] = memory.Node{Key: "r", Meta: map[string]string{
		memory.MetaState:    memory.StateArchived,
		memory.MetaLastSeen: now.Add(-time.Hour).Format(time.RFC3339),
	}}
	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	if err := c.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.nodes["r"].Meta[memory.MetaState]; got != memory.StateActive {
		t.Fatalf("reactivation failed: state = %q", got)
	}
	if got := f.nodes["r"].Meta[memory.MetaLastSeen]; got != now.Add(-time.Hour).Format(time.RFC3339) {
		t.Fatalf("lastSeen disturbed by state write: %q", got)
	}
}

func TestSweepPopulatesTransitionOnChange(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	seed(f, "old", 45, now)
	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	if err := c.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.transitions) != 1 {
		t.Fatalf("transitions = %d, want 1", len(c.transitions))
	}
	tr := c.transitions[0]
	if tr.Key != "old" || tr.From != memory.StateActive || tr.To != memory.StateStale || tr.Kind != "sweep" {
		t.Fatalf("unexpected transition: %+v", tr)
	}
}

func TestSweepNoTransitionWhenUnchanged(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	seed(f, "fresh", 1, now)
	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	if err := c.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.transitions) != 0 {
		t.Fatalf("transitions = %d, want 0 for an unchanged node", len(c.transitions))
	}
}

func TestSweepWriteFailureProducesNoTransition(t *testing.T) {
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	f := newSweepFakeMem()
	seed(f, "bad", 45, now)
	f.failOn = "bad"
	c := NewScoped(f, "s", memory.Scope{})
	c.now = func() time.Time { return now }
	if err := c.Sweep(context.Background()); err == nil {
		t.Fatal("expected the failing node's error to be returned")
	}
	if len(c.transitions) != 0 {
		t.Fatalf("transitions = %d, want 0: a failed write must not claim a transition", len(c.transitions))
	}
}
