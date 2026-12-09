package orchestrator

import (
	"context"
	"errors"
	"testing"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

func TestTheBasicPluginOffersItsCuration(t *testing.T) {
	if _, ok := contracts.Default.CurationOf(); !ok {
		t.Fatal("the orchestrator plugin registers no curation")
	}
}

func TestCurationRefusesAMergedOriginalUnlessForced(t *testing.T) {
	ctx := context.Background()
	mem := newRestoreMem()
	mem.nodes["facts/x"] = contracts.Node{Key: "facts/x", Meta: map[string]string{
		contracts.MetaState: contracts.StateArchived,
		MetaMergedInto:      "facts/umbrella",
	}}

	if _, err := (curation{}).Restore(ctx, mem, "facts/x", false); !errors.Is(err, ErrMergedOriginal) {
		t.Fatalf("restore without force = %v, want ErrMergedOriginal", err)
	}
	if _, err := (curation{}).Restore(ctx, mem, "facts/x", true); err != nil {
		t.Fatalf("restore with force = %v, want it to detach the original", err)
	}
	if mem.nodes["facts/x"].Meta[MetaMergedInto] != "" {
		t.Fatal("forced restore through the curation left MetaMergedInto set")
	}
}

func TestCurationApprovalIsReadBackByApproved(t *testing.T) {
	ctx := context.Background()
	mem := newRestoreMem()
	mem.nodes["skills/x"] = contracts.Node{Key: "skills/x", Kind: contracts.KindSkill}

	if (curation{}).Approved(mem.nodes["skills/x"]) {
		t.Fatal("a skill nobody approved reads as approved")
	}
	if err := (curation{}).ApproveSkill(ctx, mem, "skills/x", true); err != nil {
		t.Fatal(err)
	}
	if !(curation{}).Approved(mem.nodes["skills/x"]) {
		t.Fatal("an approved skill reads as not approved")
	}
	if err := (curation{}).ApproveSkill(ctx, mem, "skills/x", false); err != nil {
		t.Fatal(err)
	}
	if (curation{}).Approved(mem.nodes["skills/x"]) {
		t.Fatal("a revoked skill still reads as approved")
	}
}
