package orchestrator

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	contracts "github.com/Herrscherd/herrscher-contracts"
	"github.com/Herrscherd/herrscher-contracts/memory"
	"github.com/Herrscherd/herrscher-contracts/plugin"
)

type skillMem struct {
	nodes    map[string]memory.Node
	links    [][2]string
	recErr   error
	recalls  map[string]memory.Subgraph
	searched []memory.Query
}

func newSkillMem() *skillMem {
	return &skillMem{nodes: make(map[string]memory.Node), recalls: make(map[string]memory.Subgraph)}
}

func (m *skillMem) Recall(_ context.Context, key string, _ int) (memory.Subgraph, error) {
	if sg, ok := m.recalls[key]; ok {
		return sg, nil
	}
	if n, ok := m.nodes[key]; ok {
		return memory.Subgraph{Root: n}, nil
	}
	return memory.Subgraph{}, context.Canceled
}

func (m *skillMem) Record(_ context.Context, n memory.Node) error {
	if m.recErr != nil {
		return m.recErr
	}
	m.nodes[n.Key] = n
	return nil
}

func (m *skillMem) Search(_ context.Context, q memory.Query) ([]memory.Node, error) {
	m.searched = append(m.searched, q)
	return nil, nil
}

func (m *skillMem) Links(_ context.Context, from, to, _ string) error {
	m.links = append(m.links, [2]string{from, to})
	return nil
}

func (m *skillMem) Unlink(context.Context, string, string) error { return nil }
func (m *skillMem) Close() error                                 { return nil }

func (m *skillMem) keys() []string {
	out := make([]string, 0, len(m.nodes))
	for k := range m.nodes {
		out = append(out, k)
	}
	return out
}

func skillCurator(m memory.Memory) *Curator {
	c := NewScoped(m, "s1", memory.Scope{Project: "projects/p", Agent: "agents/a"})
	c.SetLearnedSkills(true)
	return c
}

func activeSkill(key, title, body string) memory.Node {
	return memory.Node{
		Key: key, Kind: memory.KindSkill, Title: title, Body: body,
		Meta: map[string]string{memory.MetaState: memory.StateActive},
	}
}

func TestReactWritesSkillNodePrivately(t *testing.T) {
	m := newSkillMem()
	c := skillCurator(m)

	out := c.React(context.Background(), "voilà\n<skill name=\"Retry HTTP\">\nattendre le Retry-After\n</skill>\nfini")

	n, ok := m.nodes["agents/a/skills/retry-http"]
	if !ok {
		t.Fatalf("no skill node written; got keys %v", m.keys())
	}
	if n.Kind != memory.KindSkill {
		t.Errorf("Kind = %q, want %q", n.Kind, memory.KindSkill)
	}
	if n.Body != "attendre le Retry-After" {
		t.Errorf("Body = %q", n.Body)
	}
	if n.Meta["capturedAt"] == "" || n.Meta[memory.MetaLastSeen] == "" {
		t.Errorf("missing age stamps, so the node can never become promotable: %v", n.Meta)
	}
	if strings.Contains(out, "<skill") || strings.Contains(out, "Retry-After") {
		t.Errorf("marker leaked into the reply: %q", out)
	}
	if !strings.Contains(out, "voilà") || !strings.Contains(out, "fini") {
		t.Errorf("reply lost its prose: %q", out)
	}
	assertSkillLinkedPrivately(t, m)
}

func assertSkillLinkedPrivately(t *testing.T, m *skillMem) {
	t.Helper()
	linked := false
	for _, l := range m.links {
		if l[0] == "agents/a" && l[1] == "agents/a/skills/retry-http" {
			linked = true
		}
		if l[0] == "projects/p" && l[1] == "agents/a/skills/retry-http" {
			t.Errorf("skill linked under the shared root")
		}
	}
	if !linked {
		t.Errorf("skill not linked under the agent root; links = %v", m.links)
	}
}

func TestReactSkillUpsertsInPlaceKeepingCapturedAt(t *testing.T) {
	m := newSkillMem()
	c := skillCurator(m)
	c.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	ctx := context.Background()

	c.React(ctx, `<skill name="x">première version</skill>`)
	approved := m.nodes["agents/a/skills/x"]
	approved.Meta[memory.MetaApproved] = "true"
	m.nodes["agents/a/skills/x"] = approved
	c.now = func() time.Time { return time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC) }
	c.React(ctx, `<skill name="x">seconde version</skill>`)

	if got := len(m.nodes); got != 1 {
		t.Fatalf("%d nodes, want 1 (a revision must upsert, not duplicate): %v", got, m.keys())
	}
	n := m.nodes["agents/a/skills/x"]
	if n.Body != "seconde version" {
		t.Errorf("Body = %q, want the revision", n.Body)
	}
	if n.Meta["capturedAt"] != "2026-01-01T00:00:00Z" {
		t.Errorf("capturedAt = %q; revising a skill must not reset its maturity clock", n.Meta["capturedAt"])
	}
	if n.Meta[memory.MetaLastSeen] != "2026-06-01T00:00:00Z" {
		t.Errorf("lastSeen = %q, want the revision time", n.Meta[memory.MetaLastSeen])
	}
	if n.Meta[memory.MetaApproved] != "" {
		t.Errorf("the revision kept the old approval, so a skill approved once could be rewritten into anything: %v", n.Meta)
	}
}

func TestReactSkillNeedsAPrivateScope(t *testing.T) {
	m := newSkillMem()
	c := NewScoped(m, "s1", memory.Scope{Project: "projects/p"})
	c.SetLearnedSkills(true)

	out := c.React(context.Background(), `avant <skill name="x">un corps</skill> après`)

	if len(m.nodes) != 0 {
		t.Errorf("wrote %v, want nothing: with no agent root this lands in the shared scope", m.keys())
	}
	if !strings.Contains(out, "avant") || !strings.Contains(out, "après") {
		t.Errorf("the reply lost its prose: %q", out)
	}
	if strings.Contains(out, "<skill") {
		t.Errorf("marker not stripped: %q", out)
	}
}

func TestReactSkillRejectsUnusable(t *testing.T) {
	cases := []struct{ name, reply string }{
		{"no name attribute", `<skill>un corps sans nom</skill>`},
		{"empty name", `<skill name="">un corps</skill>`},
		{"unnameable name", `<skill name="!!! ---">un corps</skill>`},
		{"empty body", `<skill name="x">   </skill>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newSkillMem()
			c := skillCurator(m)
			out := c.React(context.Background(), tc.reply)
			if len(m.nodes) != 0 {
				t.Errorf("wrote %v, want nothing", m.keys())
			}
			if tc.name != "no name attribute" && strings.Contains(out, "<skill") {
				t.Errorf("marker not stripped: %q", out)
			}
		})
	}
}

func TestReactSkillOffByDefault(t *testing.T) {
	m := newSkillMem()
	c := NewScoped(m, "s1", memory.Scope{Project: "projects/p", Agent: "agents/a"})

	out := c.React(context.Background(), `<skill name="x">un corps</skill>`)

	if len(m.nodes) != 0 {
		t.Errorf("wrote %v with the feature off", m.keys())
	}
	if !strings.Contains(out, "<skill") {
		t.Errorf("an unrecognised marker must survive verbatim rather than be eaten: %q", out)
	}
}

func TestReactSkillSurvivesAMemoryFailure(t *testing.T) {
	m := newSkillMem()
	m.recErr = context.DeadlineExceeded
	c := skillCurator(m)

	out := c.React(context.Background(), "avant <skill name=\"x\">un corps</skill> après")

	if !strings.Contains(out, "avant") || !strings.Contains(out, "après") {
		t.Errorf("a memory failure broke the reply: %q", out)
	}
}

func TestPreambleAnnouncesTheSkillMarkerOnlyWhenOn(t *testing.T) {
	m := newSkillMem()
	on, _ := skillCurator(m).takeFrame("", nil)
	if !strings.Contains(on, "<skill name=") {
		t.Errorf("feature on but the preamble never tells the model the marker exists")
	}
	off := NewScoped(m, "s1", memory.Scope{Project: "projects/p"})
	offFrame, _ := off.takeFrame("", nil)
	if strings.Contains(offFrame, "<skill name=") {
		t.Errorf("feature off but the preamble advertises a marker that does nothing")
	}
}

func TestSkillNameCapsALongName(t *testing.T) {
	got := skillName(strings.Repeat("mot ", 40))
	if r := []rune(got); len(r) > maxSkillNameRunes {
		t.Errorf("skillName produced %d runes, want <= %d", len(r), maxSkillNameRunes)
	}
	if strings.HasSuffix(got, "-") {
		t.Errorf("skillName = %q, want no trailing separator", got)
	}
}

func TestAsLearnedSkillStampsPrivateSkillCandidates(t *testing.T) {
	cases := []struct {
		name    string
		in      Candidate
		private bool
		want    memory.NodeKind
	}{
		{
			"private under skills/ becomes a skill",
			Candidate{Private: true, Node: memory.Node{Key: "skills/retry-http", Kind: memory.KindDecision}},
			true, memory.KindSkill,
		},
		{
			"private but not under skills/ is left alone",
			Candidate{Private: true, Node: memory.Node{Key: "notes/a-preference", Kind: memory.KindDecision}},
			true, memory.KindDecision,
		},
		{
			"shared under skills/ is left alone",
			Candidate{Private: false, Node: memory.Node{Key: "skills/shared-thing", Kind: memory.KindDecision}},
			true, memory.KindDecision,
		},
		{
			"a leading slash is still under skills/",
			Candidate{Private: true, Node: memory.Node{Key: "/skills/x"}},
			true, memory.KindSkill,
		},
		{
			"skills as a name prefix is not skills as a segment",
			Candidate{Private: true, Node: memory.Node{Key: "skillsets/x", Kind: memory.KindDecision}},
			true, memory.KindDecision,
		},
		{
			"no private scope leaves the candidate as it was",
			Candidate{Private: true, Node: memory.Node{Key: "skills/retry-http", Kind: memory.KindDecision}},
			false, memory.KindDecision,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := asLearnedSkill(tc.in, tc.private).Node.Kind; got != tc.want {
				t.Errorf("Kind = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLearnedSkillsMergesBothScopesPrivateWinning(t *testing.T) {
	m := newSkillMem()
	m.recalls["projects/p"] = memory.Subgraph{
		Root: memory.Node{Key: "projects/p", Kind: memory.KindProject},
		Nodes: []memory.Node{
			activeSkill("projects/p/skills/shared-only", "t", "partagée"),
			activeSkill("projects/p/skills/both", "t", "version partagée"),
			{Key: "projects/p/notes/a-fact", Kind: memory.KindDecision, Body: "un fait"},
		},
	}
	m.recalls["agents/a"] = memory.Subgraph{
		Root:  memory.Node{Key: "agents/a", Kind: memory.KindAgent},
		Nodes: []memory.Node{activeSkill("agents/a/skills/both", "t", "version privée")},
	}
	c := skillCurator(m)

	got, err := c.LearnedSkills(context.Background())
	if err != nil {
		t.Fatalf("LearnedSkills: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("%d skills, want 2 (a fact is not a skill, a name collision is not two skills): %v", len(got), got)
	}
	byName := make(map[string]memory.Node)
	for _, n := range got {
		byName[skillTail(n.Key)] = n
	}
	if byName["both"].Body != "version privée" {
		t.Errorf("collision resolved to %q, want the private copy", byName["both"].Body)
	}
	if byName["shared-only"].Body != "partagée" {
		t.Errorf("a promoted skill must reach this agent too; got %q", byName["shared-only"].Body)
	}
}

func TestLearnedSkillsSkipsInactive(t *testing.T) {
	stale := activeSkill("agents/a/skills/stale-one", "t", "vieille")
	stale.Meta[memory.MetaState] = memory.StateStale
	archived := activeSkill("agents/a/skills/archived-one", "t", "morte")
	archived.Meta[memory.MetaState] = memory.StateArchived
	implicit := memory.Node{Key: "agents/a/skills/implicit", Kind: memory.KindSkill, Body: "sans état"}

	m := newSkillMem()
	m.recalls["projects/p"] = memory.Subgraph{Root: memory.Node{Key: "projects/p"}}
	m.recalls["agents/a"] = memory.Subgraph{
		Root:  memory.Node{Key: "agents/a"},
		Nodes: []memory.Node{stale, archived, implicit},
	}

	got, err := skillCurator(m).LearnedSkills(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(got) != 1 || got[0].Key != "agents/a/skills/implicit" {
		t.Fatalf("got %v, want only the implicitly-active node (an absent state means active)", got)
	}
}

func TestLearnedSkillsSilentWhenOff(t *testing.T) {
	m := newSkillMem()
	m.recalls["agents/a"] = memory.Subgraph{
		Root:  memory.Node{Key: "agents/a"},
		Nodes: []memory.Node{activeSkill("agents/a/skills/x", "t", "un corps")},
	}
	c := NewScoped(m, "s1", memory.Scope{Project: "projects/p", Agent: "agents/a"})

	got, err := c.LearnedSkills(context.Background())

	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want nothing and no error with the feature off", got, err)
	}
}

func TestSkillUsedAdvancesLastSeenForBothKeyShapes(t *testing.T) {
	m := newSkillMem()
	const old = "2020-01-01T00:00:00Z"
	for _, n := range []memory.Node{
		{
			Key: "agents/a/skills/private-one", Kind: memory.KindSkill, Body: "p",
			Meta: map[string]string{memory.MetaLastSeen: old, "capturedAt": old},
		},
		{
			Key: "skills/distilled-one", Kind: memory.KindSkill, Body: "d",
			Meta: map[string]string{memory.MetaLastSeen: old},
		},
		{
			Key: "projects/p/skills/shared-one", Kind: memory.KindSkill, Body: "s",
			Meta: map[string]string{memory.MetaLastSeen: old},
		},
	} {
		m.nodes[n.Key] = n
	}
	m.recalls["agents/a"] = memory.Subgraph{
		Root:  memory.Node{Key: "agents/a"},
		Nodes: []memory.Node{m.nodes["agents/a/skills/private-one"], m.nodes["skills/distilled-one"]},
	}
	m.recalls["projects/p"] = memory.Subgraph{
		Root:  memory.Node{Key: "projects/p"},
		Nodes: []memory.Node{m.nodes["projects/p/skills/shared-one"]},
	}
	c := skillCurator(m)
	c.now = func() time.Time { return time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC) }

	if _, err := c.LearnedSkills(context.Background()); err != nil {
		t.Fatalf("LearnedSkills: %v", err)
	}
	c.SkillUsed(context.Background(), []string{"private-one", "distilled-one", "shared-one"})

	const want = "2026-08-25T12:00:00Z"
	for _, key := range []string{"agents/a/skills/private-one", "skills/distilled-one", "projects/p/skills/shared-one"} {
		if got := m.nodes[key].Meta[memory.MetaLastSeen]; got != want {
			t.Errorf("%s lastSeen = %q, want %q", key, got, want)
		}
	}
	if got := m.nodes["agents/a/skills/private-one"].Meta["capturedAt"]; got != old {
		t.Errorf("capturedAt = %q, want it untouched: promotion measures maturity between the two stamps", got)
	}
	if got := m.nodes["agents/a/skills/private-one"].Body; got != "p" {
		t.Errorf("Body = %q, a usage stamp must not rewrite the skill", got)
	}
}

func TestSkillUsedIgnoresWhatItCannotStamp(t *testing.T) {
	m := newSkillMem()
	m.nodes["agents/a/skills/mutated"] = memory.Node{Key: "agents/a/skills/mutated", Kind: memory.KindDecision}
	m.recalls["projects/p"] = memory.Subgraph{Root: memory.Node{Key: "projects/p"}}
	m.recalls["agents/a"] = memory.Subgraph{
		Root:  memory.Node{Key: "agents/a"},
		Nodes: []memory.Node{activeSkill("agents/a/skills/mutated", "t", "un corps")},
	}
	c := skillCurator(m)
	if _, err := c.LearnedSkills(context.Background()); err != nil {
		t.Fatalf("LearnedSkills: %v", err)
	}

	c.SkillUsed(context.Background(), []string{"never-heard-of-it", "!!!", "mutated", ""})

	if n := m.nodes["agents/a/skills/mutated"]; n.Meta[memory.MetaLastSeen] != "" {
		t.Errorf("stamped a node that is not a skill: %v", n.Meta)
	}
	if len(m.nodes) != 1 {
		t.Errorf("SkillUsed created nodes: %v", m.keys())
	}
}

func TestSkillUsedIsInertWhenOff(t *testing.T) {
	m := newSkillMem()
	m.nodes["agents/a/skills/x"] = memory.Node{Key: "agents/a/skills/x", Kind: memory.KindSkill}
	c := NewScoped(m, "s1", memory.Scope{Project: "projects/p", Agent: "agents/a"})

	c.SkillUsed(context.Background(), []string{"x"})

	if m.nodes["agents/a/skills/x"].Meta[memory.MetaLastSeen] != "" {
		t.Errorf("stamped with the feature off")
	}
}

func TestContextDoesNotReciteSkills(t *testing.T) {
	m := newSkillMem()
	m.recalls["projects/p"] = memory.Subgraph{
		Root: memory.Node{Key: "projects/p", Kind: memory.KindProject, Title: "le projet"},
		Nodes: []memory.Node{
			activeSkill("projects/p/skills/a-skill", "une skill", "LE CORPS DE LA SKILL"),
			{Key: "projects/p/notes/a-fact", Kind: memory.KindDecision, Title: "un fait", Body: "LE CORPS DU FAIT"},
		},
	}
	m.recalls["agents/a"] = memory.Subgraph{Root: memory.Node{Key: "agents/a", Kind: memory.KindAgent}}

	got := skillCurator(m).Context(context.Background())

	if strings.Contains(got, "LE CORPS DE LA SKILL") {
		t.Errorf("a skill is projected to disk and listed in the menu; reciting it here pays it twice:\n%s", got)
	}
	if !strings.Contains(got, "LE CORPS DU FAIT") {
		t.Errorf("the digest lost its facts:\n%s", got)
	}
}

func TestPromoteEligibleGatesSkillsOnApproval(t *testing.T) {
	mature := map[string]string{
		"capturedAt":        "2026-01-01T00:00:00Z",
		memory.MetaLastSeen: "2026-06-01T00:00:00Z",
	}
	approved := map[string]string{memory.MetaApproved: "true"}
	for k, v := range mature {
		approved[k] = v
	}

	l := &Learner{promoteMinAge: 24 * time.Hour}

	cases := []struct {
		name string
		node memory.Node
		want bool
	}{
		{"a mature fact needs no approval", memory.Node{Kind: memory.KindDecision, Meta: mature}, true},
		{"a mature skill without approval stays private", memory.Node{Kind: memory.KindSkill, Meta: mature}, false},
		{"a mature skill with approval crosses", memory.Node{Kind: memory.KindSkill, Meta: approved}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := l.promoteEligible(tc.node); got != tc.want {
				t.Errorf("promoteEligible = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestApproveSkillMarksAndUnmarks(t *testing.T) {
	m := newSkillMem()
	m.nodes["agents/a/skills/x"] = memory.Node{
		Key: "agents/a/skills/x", Kind: memory.KindSkill, Body: "un corps",
	}
	ctx := context.Background()

	if err := ApproveSkill(ctx, m, "agents/a/skills/x", true); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if m.nodes["agents/a/skills/x"].Meta[memory.MetaApproved] != "true" {
		t.Errorf("not approved: %v", m.nodes["agents/a/skills/x"].Meta)
	}
	if m.nodes["agents/a/skills/x"].Body != "un corps" {
		t.Errorf("approval rewrote the skill")
	}

	if err := ApproveSkill(ctx, m, "agents/a/skills/x", false); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, still := m.nodes["agents/a/skills/x"].Meta[memory.MetaApproved]; still {
		t.Errorf("revoke left the mark: %v", m.nodes["agents/a/skills/x"].Meta)
	}
}

func TestApproveSkillRefusesWhatIsNotASkill(t *testing.T) {
	m := newSkillMem()
	m.nodes["projects/p/notes/a-fact"] = memory.Node{
		Key: "projects/p/notes/a-fact", Kind: memory.KindDecision,
	}
	err := ApproveSkill(context.Background(), m, "projects/p/notes/a-fact", true)
	if err == nil {
		t.Fatal("approved a node that is not a skill")
	}
	if !errors.Is(err, ErrNotSkill) {
		t.Errorf("ApproveSkill error = %v, want it to wrap ErrNotSkill", err)
	}
}

func TestRejectedSkillLeavesTheSessionsAndSurvivesTheSweep(t *testing.T) {
	const key = "agents/a/skills/x"
	now := time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
	store := newSkillMem()
	store.nodes[key] = memory.Node{Key: key, Kind: memory.KindSkill, Body: "un corps", Meta: map[string]string{
		memory.MetaApproved: "true",
		memory.MetaLastSeen: now.Format(time.RFC3339),
	}}
	ctx := context.Background()
	if err := RejectSkill(ctx, store, key); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if store.nodes[key].Meta[memory.MetaApproved] != "" {
		t.Error("a rejected skill stays approved")
	}
	curator := NewScoped(store, "s", memory.Scope{})
	curator.now = func() time.Time { return now }
	if err := curator.Sweep(ctx); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if isActiveSkill(store.nodes[key]) {
		t.Errorf("the sweep brought a rejected skill back: %v", store.nodes[key].Meta)
	}
	if store.nodes[key].Body != "un corps" {
		t.Error("the refusal rewrote the skill")
	}
}

func TestRejectedSkillComesBackWhenSomebodyWantsIt(t *testing.T) {
	const key = "agents/a/skills/x"
	comebacks := map[string]func(context.Context, memory.Memory) error{
		"restored": func(ctx context.Context, store memory.Memory) error {
			_, err := Restore(ctx, store, key)
			return err
		},
		"approved": func(ctx context.Context, store memory.Memory) error {
			return ApproveSkill(ctx, store, key, true)
		},
		"written again": func(ctx context.Context, store memory.Memory) error {
			NewScoped(store, "s", memory.Scope{Agent: "agents/a", Project: "projects/p"}).recordSkill(ctx, "x", "un autre corps")
			return nil
		},
	}
	for name, comeBack := range comebacks {
		t.Run(name, func(t *testing.T) {
			store := newSkillMem()
			store.nodes[key] = memory.Node{Key: key, Kind: memory.KindSkill, Body: "un corps"}
			ctx := context.Background()
			if err := RejectSkill(ctx, store, key); err != nil {
				t.Fatalf("reject: %v", err)
			}
			if err := comeBack(ctx, store); err != nil {
				t.Fatalf("come back: %v", err)
			}
			if !isActiveSkill(store.nodes[key]) || store.nodes[key].Meta[memory.MetaRejected] != "" {
				t.Errorf("the skill is still rejected: %v", store.nodes[key].Meta)
			}
		})
	}
}

func TestApprovingLeavesAMergedOriginalArchived(t *testing.T) {
	const key = "agents/a/skills/x"
	store := newSkillMem()
	store.nodes[key] = memory.Node{Key: key, Kind: memory.KindSkill, Meta: map[string]string{
		MetaMergedInto:   "agents/a/skills/all",
		memory.MetaState: memory.StateArchived,
	}}
	ctx := context.Background()
	if err := errors.Join(RejectSkill(ctx, store, key), ApproveSkill(ctx, store, key, true)); err != nil {
		t.Fatal(err)
	}
	if isActiveSkill(store.nodes[key]) {
		t.Errorf("an approval brought back a merged original: %v", store.nodes[key].Meta)
	}
}

func TestRejectSkillRefusesWhatIsNotASkill(t *testing.T) {
	store := newSkillMem()
	store.nodes["projects/p/notes/a-fact"] = memory.Node{Key: "projects/p/notes/a-fact", Kind: memory.KindDecision}
	if err := RejectSkill(context.Background(), store, "projects/p/notes/a-fact"); !errors.Is(err, ErrNotSkill) {
		t.Errorf("RejectSkill error = %v, want it to wrap ErrNotSkill", err)
	}
}

func TestLearnedSkillsSettingIsDeclaredAndOffByDefault(t *testing.T) {
	var found *contracts.Setting
	for _, p := range plugin.Default.Orchestrators() {
		for i := range p.Manifest.Config {
			if p.Manifest.Config[i].Env == "MEMORY_LEARNED_SKILLS" {
				found = &p.Manifest.Config[i]
			}
		}
	}
	if found == nil {
		t.Fatal("MEMORY_LEARNED_SKILLS is not declared in the manifest, so `herrscher init` can never offer it")
	}
	if found.Key != "learned-skills" {
		t.Errorf("Key = %q, want %q", found.Key, "learned-skills")
	}
	if found.Required {
		t.Errorf("an opt-in feature must not be Required")
	}
	if boolSetting("", false) {
		t.Errorf("an unset MEMORY_LEARNED_SKILLS must read as off")
	}
}
