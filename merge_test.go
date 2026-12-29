package orchestrator

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Herrscherd/herrscher-contracts/memory"
)

type mergeMem struct {
	nodes    []memory.Node
	records  []memory.Node
	links    [][3]string
	recErrOn string
}

func (m *mergeMem) Record(_ context.Context, n memory.Node) error {
	if m.recErrOn != "" && n.Key == m.recErrOn {
		return context.DeadlineExceeded
	}
	m.records = append(m.records, n)
	return nil
}

func (m *mergeMem) Recall(_ context.Context, key string, _ int) (memory.Subgraph, error) {
	return memory.Subgraph{Root: memory.Node{Key: key}}, nil
}

func (m *mergeMem) Search(context.Context, memory.Query) ([]memory.Node, error) {
	return m.nodes, nil
}

func (m *mergeMem) Links(_ context.Context, from, to, rel string) error {
	m.links = append(m.links, [3]string{from, to, rel})
	return nil
}
func (m *mergeMem) Unlink(context.Context, string, string) error { return nil }
func (m *mergeMem) Close() error                                 { return nil }

type fakeMerger struct {
	calls  [][]memory.Node
	result []Umbrella
	err    error
}

func (f *fakeMerger) Extract(context.Context, string, string) ([]Candidate, error) {
	return nil, nil
}

func (f *fakeMerger) Merge(_ context.Context, cands []memory.Node) ([]Umbrella, error) {
	f.calls = append(f.calls, cands)
	return f.result, f.err
}

type plainExt struct{}

func (plainExt) Extract(context.Context, string, string) ([]Candidate, error) { return nil, nil }

func stale(key, domain string) memory.Node {
	return memory.Node{Key: key, Body: key, Meta: map[string]string{
		"domain": domain, memory.MetaState: memory.StateStale,
	}}
}

func learnerWith(mem memory.Memory, ex Extractor, minNodes, maxNodes int) *Learner {
	l := NewLearner(mem, "s", memory.Scope{}, ex, "", 0)
	l.SetMerge(minNodes, maxNodes, "stale")
	return l
}

func TestMergeNoMergerIsNoop(t *testing.T) {
	mem := &mergeMem{nodes: []memory.Node{stale("a", "d"), stale("b", "d")}}
	l := learnerWith(mem, plainExt{}, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(mem.records) != 0 || len(mem.links) != 0 {
		t.Fatalf("no-merger must be a no-op; got %d records %d links", len(mem.records), len(mem.links))
	}
}

func TestMergeDisabledWhenMinZero(t *testing.T) {
	mem := &mergeMem{nodes: []memory.Node{stale("a", "d"), stale("b", "d")}}
	f := &fakeMerger{}
	l := learnerWith(mem, f, 0, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("mergeMin<=0 must not call the merger; got %d calls", len(f.calls))
	}
}

func TestMergeBelowThresholdNoCall(t *testing.T) {
	mem := &mergeMem{nodes: []memory.Node{stale("a", "d")}}
	f := &fakeMerger{}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("below threshold must not call merger; got %d", len(f.calls))
	}
}

func TestMergeHappyPathWritesAndArchives(t *testing.T) {
	a, b := stale("facts/a", "d"), stale("facts/b", "d")
	a.Meta[memory.MetaLastSeen] = "2026-01-01T00:00:00Z"
	mem := &mergeMem{nodes: []memory.Node{a, b}}
	f := &fakeMerger{result: []Umbrella{{
		Node:   memory.Node{Key: "facts/umbrella", Body: "fused"},
		Merged: []string{"facts/a", "facts/b"},
	}}}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	assertUmbrellaRecorded(t, mem)
	assertArchivedOriginal(t, mem, "facts/a")
	assertArchivedOriginal(t, mem, "facts/b")
	assertLastSeenKept(t, mem, "facts/a", "2026-01-01T00:00:00Z")
	assertMergedIntoLinks(t, mem, "facts/a", "facts/b")
}

func assertUmbrellaRecorded(t *testing.T, mem *mergeMem) {
	t.Helper()
	for _, r := range mem.records {
		if r.Key == "facts/umbrella" && r.Body == "fused" {
			return
		}
	}
	t.Fatal("umbrella node was not recorded")
}

func lastRecord(mem *mergeMem, key string) *memory.Node {
	var got *memory.Node
	for i := range mem.records {
		if mem.records[i].Key == key {
			got = &mem.records[i]
		}
	}
	return got
}

func assertArchivedOriginal(t *testing.T, mem *mergeMem, key string) {
	t.Helper()
	got := lastRecord(mem, key)
	if got == nil {
		t.Fatalf("original %s not re-recorded", key)
	}
	if got.Meta[MetaMergedInto] != "facts/umbrella" {
		t.Errorf("%s: mergedInto=%q, want facts/umbrella", key, got.Meta[MetaMergedInto])
	}
	if got.Meta[memory.MetaState] != memory.StateArchived {
		t.Errorf("%s: state=%q, want archived", key, got.Meta[memory.MetaState])
	}
}

func assertLastSeenKept(t *testing.T, mem *mergeMem, key, want string) {
	t.Helper()
	for i := range mem.records {
		if mem.records[i].Key == key && mem.records[i].Meta[memory.MetaLastSeen] != want {
			t.Errorf("%s lastSeen changed to %q", key, mem.records[i].Meta[memory.MetaLastSeen])
		}
	}
}

func assertMergedIntoLinks(t *testing.T, mem *mergeMem, keys ...string) {
	t.Helper()
	linked := make(map[string]bool, len(keys))
	for _, ln := range mem.links {
		if ln[1] == "facts/umbrella" && ln[2] == "merged-into" {
			linked[ln[0]] = true
		}
	}
	for _, k := range keys {
		if !linked[k] {
			t.Errorf("missing merged-into link from %s", k)
		}
	}
}

func TestMergeRejectsInvalidUmbrellaKeepsValid(t *testing.T) {
	mem := &mergeMem{nodes: []memory.Node{stale("facts/a", "d"), stale("facts/b", "d")}}
	f := &fakeMerger{result: []Umbrella{
		{Node: memory.Node{Key: "facts/bad", Body: "x"}, Merged: []string{"facts/a"}},
		{Node: memory.Node{Key: "", Body: "x"}, Merged: []string{"facts/a", "facts/b"}},
		{Node: memory.Node{Key: "facts/e", Body: ""}, Merged: []string{"facts/a", "facts/b"}},
		{Node: memory.Node{Key: "facts/a", Body: "x"}, Merged: []string{"facts/a", "facts/b"}},
		{Node: memory.Node{Key: "facts/f", Body: "x"}, Merged: []string{"facts/a", "facts/z"}},
		{Node: memory.Node{Key: "facts/good", Body: "ok"}, Merged: []string{"facts/a", "facts/b"}},
	}}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	umbrellas := 0
	for _, r := range mem.records {
		if strings.HasPrefix(r.Key, "facts/") && r.Body == "ok" {
			umbrellas++
		}
		if r.Key == "facts/bad" || r.Key == "facts/e" || r.Key == "facts/f" {
			t.Errorf("invalid umbrella %s was recorded", r.Key)
		}
	}
	if umbrellas != 1 {
		t.Fatalf("expected exactly the 1 valid umbrella recorded, got %d", umbrellas)
	}
}

func TestMergeGroupsByDomainNotMixed(t *testing.T) {
	mem := &mergeMem{nodes: []memory.Node{stale("a", "d1"), stale("b", "d2")}}
	f := &fakeMerger{}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("distinct domains below threshold must not be merged; got %d calls", len(f.calls))
	}
}

func TestMergeRespectsCap(t *testing.T) {
	var nodes []memory.Node
	for _, k := range []string{"a", "b", "c", "d", "e"} {
		nodes = append(nodes, stale(k, "d"))
	}
	mem := &mergeMem{nodes: nodes}
	f := &fakeMerger{}
	l := learnerWith(mem, f, 2, 3)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(f.calls) != 1 || len(f.calls[0]) != 3 {
		t.Fatalf("cap not respected: want 1 call of 3 nodes, got %d calls, first len %d", len(f.calls), func() int {
			if len(f.calls) == 0 {
				return -1
			}
			return len(f.calls[0])
		}())
	}
}

func TestMergeTargetFiltersToStale(t *testing.T) {
	active := stale("act", "d")
	active.Meta[memory.MetaState] = memory.StateActive
	mem := &mergeMem{nodes: []memory.Node{stale("s1", "d"), stale("s2", "d"), active}}
	f := &fakeMerger{}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("want 1 call, got %d", len(f.calls))
	}
	for _, n := range f.calls[0] {
		if n.Key == "act" {
			t.Error("active node leaked into a stale-target merge")
		}
	}
}

func TestSweepSkipsMergedOriginals(t *testing.T) {
	fresh := "2026-07-30T00:00:00Z"
	n := memory.Node{Key: "facts/a", Body: "x", Meta: map[string]string{
		MetaMergedInto:      "facts/u",
		memory.MetaState:    memory.StateArchived,
		memory.MetaLastSeen: fresh,
	}}
	mem := &mergeMem{nodes: []memory.Node{n}}
	c := NewScoped(mem, "s", memory.Scope{})
	c.SetStaleness(30*24*time.Hour, 90*24*time.Hour)
	if err := c.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	for _, r := range mem.records {
		if r.Key == "facts/a" {
			t.Fatalf("merged original was rewritten by Sweep (state now %q)", r.Meta[memory.MetaState])
		}
	}
}

func TestMergeBestEffortOnOriginalRecordError(t *testing.T) {
	mem := &mergeMem{
		nodes:    []memory.Node{stale("facts/a", "d"), stale("facts/b", "d")},
		recErrOn: "facts/a",
	}
	f := &fakeMerger{result: []Umbrella{{
		Node:   memory.Node{Key: "facts/u", Body: "fused"},
		Merged: []string{"facts/a", "facts/b"},
	}}}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err == nil {
		t.Error("Merge did not report the failed original record")
	}
	var sawUmbrella, sawB bool
	for _, r := range mem.records {
		if r.Key == "facts/u" {
			sawUmbrella = true
		}
		if r.Key == "facts/b" && r.Meta[memory.MetaState] == memory.StateArchived {
			sawB = true
		}
	}
	if !sawUmbrella {
		t.Error("umbrella not written despite a per-original failure")
	}
	if !sawB {
		t.Error("sibling facts/b not archived despite facts/a failing")
	}
}

func TestSetMergeDefaults(t *testing.T) {
	l := NewLearner(&mergeMem{}, "s", memory.Scope{}, &fakeMerger{}, "", 0)
	l.SetMerge(3, 0, "bogus")
	if l.mergeMax != defaultMergeMax {
		t.Errorf("mergeMax=%d, want %d", l.mergeMax, defaultMergeMax)
	}
	if l.mergeTarget != mergeTargetStale {
		t.Errorf("mergeTarget=%v, want stale", l.mergeTarget)
	}
	l.SetMerge(2, 10, "active")
	if l.mergeMax != 10 || l.mergeTarget != mergeTargetActive || l.mergeMin != 2 {
		t.Errorf("SetMerge did not apply valid values: min=%d max=%d target=%v", l.mergeMin, l.mergeMax, l.mergeTarget)
	}
}

func TestMergeRejectsUmbrellaCollidingWithExistingNode(t *testing.T) {
	other := stale("other", "d2")
	other.Meta[memory.MetaState] = memory.StateActive
	mem := &mergeMem{nodes: []memory.Node{stale("facts/a", "d"), stale("facts/b", "d"), other}}
	f := &fakeMerger{result: []Umbrella{{
		Node:   memory.Node{Key: "other", Body: "fused"},
		Merged: []string{"facts/a", "facts/b"},
	}}}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	for _, r := range mem.records {
		if r.Key == "other" && r.Body == "fused" {
			t.Fatal("umbrella overwrote an existing out-of-group node")
		}
	}
}

func TestMergeRejectsDuplicateUmbrellaKeyInSamePass(t *testing.T) {
	mem := &mergeMem{nodes: []memory.Node{
		stale("facts/a", "d"), stale("facts/b", "d"),
		stale("facts/c", "d"), stale("facts/d", "d"),
	}}
	f := &fakeMerger{result: []Umbrella{
		{Node: memory.Node{Key: "facts/dup", Body: "first"}, Merged: []string{"facts/a", "facts/b"}},
		{Node: memory.Node{Key: "facts/dup", Body: "second"}, Merged: []string{"facts/c", "facts/d"}},
	}}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	var dupWrites, dupUmbrellaTransitions int
	for _, r := range mem.records {
		if r.Key == "facts/dup" {
			dupWrites++
			if r.Body == "second" {
				t.Fatal("second umbrella overwrote the first under a shared key")
			}
		}
	}
	if dupWrites != 1 {
		t.Fatalf("umbrella key written %d times, want exactly 1", dupWrites)
	}
	for _, tr := range l.transitions {
		if tr.Key == "facts/dup" {
			dupUmbrellaTransitions++
		}
	}
	if dupUmbrellaTransitions != 1 {
		t.Fatalf("umbrella key produced %d transitions, want 1", dupUmbrellaTransitions)
	}
}

func TestMergePopulatesTransitions(t *testing.T) {
	a, b := stale("facts/a", "d"), stale("facts/b", "d")
	mem := &mergeMem{nodes: []memory.Node{a, b}}
	f := &fakeMerger{result: []Umbrella{{
		Node:   memory.Node{Key: "facts/umbrella", Body: "fused"},
		Merged: []string{"facts/a", "facts/b"},
	}}}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err != nil {
		t.Fatalf("Merge: %v", err)
	}
	if len(l.transitions) != 3 {
		t.Fatalf("transitions = %d, want 3 (1 umbrella + 2 originals): %+v", len(l.transitions), l.transitions)
	}
	var sawUmbrella, sawA, sawB bool
	for _, tr := range l.transitions {
		if tr.Kind != "merge" {
			t.Errorf("transition kind = %q, want merge", tr.Kind)
		}
		switch tr.Key {
		case "facts/umbrella":
			sawUmbrella = tr.From == "" && tr.To == memory.StateActive
		case "facts/a":
			sawA = tr.From == memory.StateStale && tr.To == memory.StateArchived
		case "facts/b":
			sawB = tr.From == memory.StateStale && tr.To == memory.StateArchived
		}
	}
	if !sawUmbrella || !sawA || !sawB {
		t.Fatalf("missing expected transition(s): umbrella=%v a=%v b=%v (%+v)", sawUmbrella, sawA, sawB, l.transitions)
	}
}

func TestMergeTransitionSkippedOnOriginalRecordError(t *testing.T) {
	mem := &mergeMem{
		nodes:    []memory.Node{stale("facts/a", "d"), stale("facts/b", "d")},
		recErrOn: "facts/a",
	}
	f := &fakeMerger{result: []Umbrella{{
		Node:   memory.Node{Key: "facts/u", Body: "fused"},
		Merged: []string{"facts/a", "facts/b"},
	}}}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Merge(context.Background()); err == nil {
		t.Error("Merge did not report the failed original record")
	}
	for _, tr := range l.transitions {
		if tr.Key == "facts/a" {
			t.Fatalf("facts/a must not produce a transition: its archive Record failed")
		}
	}
	if len(l.transitions) != 2 {
		t.Fatalf("transitions = %d, want 2 (umbrella + facts/b): %+v", len(l.transitions), l.transitions)
	}
}

func TestConsolidateRunsMerge(t *testing.T) {
	mem := &mergeMem{nodes: []memory.Node{stale("facts/a", "d"), stale("facts/b", "d")}}
	f := &fakeMerger{}
	l := learnerWith(mem, f, 2, 40)
	if err := l.Consolidate(context.Background()); err != nil {
		t.Fatalf("Consolidate: %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("Consolidate did not invoke Merge exactly once; merger calls=%d", len(f.calls))
	}
}
