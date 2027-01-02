package orchestrator

import (
	"context"
	"errors"
	"testing"

	contracts "github.com/Herrscherd/herrscher-contracts"
	"github.com/Herrscherd/herrscher-contracts/command"
	"github.com/Herrscherd/herrscher-contracts/memory"
	"github.com/Herrscherd/herrscher-contracts/plugin"
)

func lendOver(mem memory.Memory) plugin.MemoryLender {
	return func(_ context.Context, use func(memory.Memory) (contracts.Result, error)) (contracts.Result, error) {
		return use(mem)
	}
}

func mountedMemoryTree(t *testing.T, lend plugin.MemoryLender) *command.Tree {
	t.Helper()
	families, err := memoryCommands(lend)
	if err != nil {
		t.Fatalf("declaring the memory commands: %v", err)
	}
	var tree command.Tree
	for index := range families {
		if err := tree.Insert(command.PluginRoot(), families[index]); err != nil {
			t.Fatalf("mounting the memory commands: %v", err)
		}
	}
	return &tree
}

func leafAt(t *testing.T, tree *command.Tree, family, commandLine string) command.MountedLeaf {
	t.Helper()
	leaf, rest, ok := tree.Lookup([]string{family, commandLine})
	if !ok || len(rest) != 0 {
		t.Fatalf("no command %s %s", family, commandLine)
	}
	return leaf
}

func TestMemoryCommandsDeclareTheirFamiliesAndPaths(t *testing.T) {
	tree := mountedMemoryTree(t, lendOver(newRestoreMem()))
	leafAt(t, tree, "memory", "restore")
	leafAt(t, tree, "skill", "approve")
}

func TestMemoryCommandsDeclareTheirEffectsAndFolder(t *testing.T) {
	tree := mountedMemoryTree(t, lendOver(newRestoreMem()))
	restore := leafAt(t, tree, "memory", "restore").Facts()
	if restore.Effect != contracts.EffectWrite || restore.Resource != contracts.ResourceFolder {
		t.Fatalf("memory restore declares effect %v on %v, want write on the folder", restore.Effect, restore.Resource)
	}
	approve := leafAt(t, tree, "skill", "approve").Facts()
	if approve.Effect != contracts.EffectAdmin || approve.Resource != contracts.ResourceFolder {
		t.Fatalf("skill approve declares effect %v on %v, want admin on the folder", approve.Effect, approve.Resource)
	}
	if approve.Sessions != command.SessionNever {
		t.Fatalf("skill approve sessions = %v, want never, as an admin command under the plugin root", approve.Sessions)
	}
}

func TestMemoryCommandsBorrowTheMemoryThroughTheLender(t *testing.T) {
	mem := newRestoreMem()
	mem.nodes["facts/x"] = memory.Node{Key: "facts/x"}
	lends := 0
	lend := func(_ context.Context, use func(memory.Memory) (contracts.Result, error)) (contracts.Result, error) {
		lends++
		return use(mem)
	}
	tree := mountedMemoryTree(t, lend)
	if _, err := leafAt(t, tree, "memory", "restore").Exec(context.Background(), command.Input{Args: map[string]string{"key": "facts/x"}}); err != nil {
		t.Fatal(err)
	}
	if lends != 1 {
		t.Fatalf("the lender was called %d times, want once per run", lends)
	}
}

func TestRestoreRefusesAMergedOriginalUnlessForced(t *testing.T) {
	ctx := context.Background()
	mem := newRestoreMem()
	mem.nodes["facts/x"] = memory.Node{Key: "facts/x", Meta: map[string]string{
		memory.MetaState: memory.StateArchived,
		MetaMergedInto:   "facts/umbrella",
	}}
	restore := leafAt(t, mountedMemoryTree(t, lendOver(mem)), "memory", "restore")

	if _, err := restore.Exec(ctx, command.Input{Args: map[string]string{"key": "facts/x"}}); !errors.Is(err, ErrMergedOriginal) {
		t.Fatalf("restore without force = %v, want ErrMergedOriginal", err)
	}
	result, err := restore.Exec(ctx, command.Input{Args: map[string]string{"key": "facts/x", "force": "true"}})
	if err != nil {
		t.Fatalf("restore with force = %v, want it to detach the original", err)
	}
	if notice, ok := result.Notice(); !ok || notice.Code != contracts.CodeMemoryRestored {
		t.Fatalf("restore replied %v, want the memory.restored notice", result)
	}
	if mem.nodes["facts/x"].Meta[MetaMergedInto] != "" {
		t.Fatal("forced restore through the command left MetaMergedInto set")
	}
}

type recallFailingMemory struct {
	memory.Memory

	err error
}

func (m recallFailingMemory) Recall(context.Context, string, int) (memory.Subgraph, error) {
	return memory.Subgraph{}, m.err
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
	approve := leafAt(t, mountedMemoryTree(t, lendOver(mem)), "skill", "approve")
	_, err := approve.Exec(context.Background(), command.Input{Args: map[string]string{"key": "skills/x"}})
	noticed, ok := errors.AsType[contracts.NoticeError](err)
	if !ok {
		t.Fatal("a skill approval failure must be a NoticeError")
	}
	if code := noticed.Notice().Code; code != contracts.CodeUnexpected {
		t.Fatalf("code = %v, want %v", code, contracts.CodeUnexpected)
	}
}

func TestSkillApproveIsReadBackByTheApprovedMeta(t *testing.T) {
	ctx := context.Background()
	mem := newRestoreMem()
	mem.nodes["skills/x"] = memory.Node{Key: "skills/x", Kind: memory.KindSkill}
	approve := leafAt(t, mountedMemoryTree(t, lendOver(mem)), "skill", "approve")

	if mem.nodes["skills/x"].Meta[memory.MetaApproved] != "" {
		t.Fatal("a skill nobody approved reads as approved")
	}
	result, err := approve.Exec(ctx, command.Input{Args: map[string]string{"key": "skills/x"}})
	if err != nil {
		t.Fatal(err)
	}
	if notice, ok := result.Notice(); !ok || notice.Code != contracts.CodeSkillApproved {
		t.Fatalf("approve replied %v, want the skill.approved notice", result)
	}
	if mem.nodes["skills/x"].Meta[memory.MetaApproved] == "" {
		t.Fatal("an approved skill reads as not approved")
	}
	result, err = approve.Exec(ctx, command.Input{Args: map[string]string{"key": "skills/x", "revoke": "true"}})
	if err != nil {
		t.Fatal(err)
	}
	if notice, ok := result.Notice(); !ok || notice.Code != contracts.CodeSkillRevoked {
		t.Fatalf("revoke replied %v, want the skill.revoked notice", result)
	}
	if mem.nodes["skills/x"].Meta[memory.MetaApproved] != "" {
		t.Fatal("a revoked skill still reads as approved")
	}
}

func TestSkillRejectIsAnAdminCommandThatAnswersWithItsNotice(t *testing.T) {
	mem := newRestoreMem()
	mem.nodes["skills/x"] = memory.Node{Key: "skills/x", Kind: memory.KindSkill}
	reject := leafAt(t, mountedMemoryTree(t, lendOver(mem)), "skill", "reject")
	if facts := reject.Facts(); facts.Effect != contracts.EffectAdmin || facts.Resource != contracts.ResourceFolder || facts.Sessions != command.SessionNever {
		t.Fatalf("skill reject declares %v on %v for sessions %v, want admin on the folder and no session", facts.Effect, facts.Resource, facts.Sessions)
	}
	result, err := reject.Exec(context.Background(), command.Input{Args: map[string]string{"key": "skills/x"}})
	if err != nil {
		t.Fatal(err)
	}
	if notice, ok := result.Notice(); !ok || notice.Code != contracts.CodeSkillRejected {
		t.Fatalf("reject replied %v, want the skill.rejected notice", result)
	}
	if mem.nodes["skills/x"].Meta[memory.MetaState] != memory.StateArchived {
		t.Fatal("a rejected skill is not archived")
	}
}
