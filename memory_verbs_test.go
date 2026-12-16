package orchestrator

import (
	"context"
	"errors"
	"testing"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

func TestTheOrchestratorOffersItsMemoryVerbsWithDeclaredAccess(t *testing.T) {
	verbs := memoryVerbs()
	if len(verbs) != 2 {
		t.Fatalf("memoryVerbs() = %d verbs, want restore and skill approve", len(verbs))
	}
	for _, verb := range verbs {
		if !verb.Cmd.Access.Valid() {
			t.Fatalf("verb %v declares no valid access", verb.Cmd.Path)
		}
	}
}

func TestTheMemoryVerbsDeclareTheirCommandPaths(t *testing.T) {
	verbs := memoryVerbs()
	if got := verbs[0].Cmd.Path; len(got) != 2 || got[0] != "memory" || got[1] != "restore" {
		t.Fatalf("first verb path = %v, want [memory restore]", got)
	}
	if got := verbs[1].Cmd.Path; len(got) != 2 || got[0] != "skill" || got[1] != "approve" {
		t.Fatalf("second verb path = %v, want [skill approve]", got)
	}
	for _, verb := range verbs {
		if verb.Run == nil {
			t.Fatalf("verb %v has no run", verb.Cmd.Path)
		}
	}
}

func TestDeclaredPanicsWhenTheDeclarationIsRefused(t *testing.T) {
	defer func() {
		refusal, ok := recover().(error)
		if !ok || !errors.Is(refusal, contracts.ErrParam) {
			t.Fatalf("declared panicked with %v, want the ErrParam refusal", refusal)
		}
	}()
	declared(contracts.Cmd{}, contracts.ErrParam)
	t.Fatal("declared returned a refused declaration")
}

func TestRestoreVerbRefusesAMergedOriginalUnlessForced(t *testing.T) {
	ctx := context.Background()
	mem := newRestoreMem()
	mem.nodes["facts/x"] = contracts.Node{Key: "facts/x", Meta: map[string]string{
		contracts.MetaState: contracts.StateArchived,
		MetaMergedInto:      "facts/umbrella",
	}}
	restore := restoreVerb().Run

	if _, err := restore(ctx, mem, contracts.Input{Args: map[string]string{"key": "facts/x"}}); !errors.Is(err, ErrMergedOriginal) {
		t.Fatalf("restore without force = %v, want ErrMergedOriginal", err)
	}
	result, err := restore(ctx, mem, contracts.Input{Args: map[string]string{"key": "facts/x", "force": "true"}})
	if err != nil {
		t.Fatalf("restore with force = %v, want it to detach the original", err)
	}
	if notice, ok := result.Notice(); !ok || notice.Code != contracts.CodeMemoryRestored {
		t.Fatalf("restore replied %v, want the memory.restored notice", result)
	}
	if mem.nodes["facts/x"].Meta[MetaMergedInto] != "" {
		t.Fatal("forced restore through the verb left MetaMergedInto set")
	}
}

func TestSkillApproveVerbDeclaresAdminAccessOnTheFolder(t *testing.T) {
	access := skillApproveVerb().Cmd.Access
	if access.Resource != contracts.ResourceFolder || access.Level != contracts.LevelAdmin {
		t.Fatalf("skill approve declares %+v, want the folder at admin level", access)
	}
}

type recallFailingMemory struct {
	contracts.Memory

	err error
}

func (m recallFailingMemory) Recall(context.Context, string, int) (contracts.Subgraph, error) {
	return contracts.Subgraph{}, m.err
}

func TestApprovalFailureCarriesUnexpectedNotice(t *testing.T) {
	cause := errors.New("store locked")
	noticed, ok := errors.AsType[contracts.NoticeError](approvalFailure(cause))
	if !ok {
		t.Fatal("approvalFailure must be a NoticeError, or the CLI keeps its text in English")
	}
	if code := noticed.Notice().Code; code != contracts.CodeUnexpected {
		t.Fatalf("code = %v, want %v", code, contracts.CodeUnexpected)
	}
	if !errors.Is(approvalFailure(cause), cause) {
		t.Fatal("approvalFailure must keep the cause reachable with errors.Is")
	}
}

func TestApprovalFailureKeepsAnExistingNotice(t *testing.T) {
	if got := contracts.NoticeOf(approvalFailure(ErrMergedOriginal)); got.Code != contracts.CodeNodeMerged {
		t.Fatalf("approvalFailure replaced the typed notice: code %v", got.Code)
	}
}

func TestSkillApproveFailureTravelsAsAnUnexpectedNotice(t *testing.T) {
	mem := recallFailingMemory{err: errors.New("store locked")}
	_, err := skillApproveVerb().Run(context.Background(), mem, contracts.Input{Args: map[string]string{"key": "skills/x"}})
	noticed, ok := errors.AsType[contracts.NoticeError](err)
	if !ok {
		t.Fatal("a skill approval failure must be a NoticeError")
	}
	if code := noticed.Notice().Code; code != contracts.CodeUnexpected {
		t.Fatalf("code = %v, want %v", code, contracts.CodeUnexpected)
	}
}

func TestSkillApproveVerbIsReadBackByTheApprovedMeta(t *testing.T) {
	ctx := context.Background()
	mem := newRestoreMem()
	mem.nodes["skills/x"] = contracts.Node{Key: "skills/x", Kind: contracts.KindSkill}
	approve := skillApproveVerb().Run

	if mem.nodes["skills/x"].Meta[contracts.MetaApproved] != "" {
		t.Fatal("a skill nobody approved reads as approved")
	}
	result, err := approve(ctx, mem, contracts.Input{Args: map[string]string{"key": "skills/x"}})
	if err != nil {
		t.Fatal(err)
	}
	if notice, ok := result.Notice(); !ok || notice.Code != contracts.CodeSkillApproved {
		t.Fatalf("approve replied %v, want the skill.approved notice", result)
	}
	if mem.nodes["skills/x"].Meta[contracts.MetaApproved] == "" {
		t.Fatal("an approved skill reads as not approved")
	}
	result, err = approve(ctx, mem, contracts.Input{Args: map[string]string{"key": "skills/x", "revoke": "true"}})
	if err != nil {
		t.Fatal(err)
	}
	if notice, ok := result.Notice(); !ok || notice.Code != contracts.CodeSkillRevoked {
		t.Fatalf("revoke replied %v, want the skill.revoked notice", result)
	}
	if mem.nodes["skills/x"].Meta[contracts.MetaApproved] != "" {
		t.Fatal("a revoked skill still reads as approved")
	}
}
