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
