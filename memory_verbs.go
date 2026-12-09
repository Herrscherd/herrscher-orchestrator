package orchestrator

import (
	"context"
	"embed"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

//go:embed en.json fr.json
var messages embed.FS

func memoryVerbs() []contracts.MemoryVerb {
	return []contracts.MemoryVerb{restoreVerb(), skillApproveVerb()}
}

func restoreVerb() contracts.MemoryVerb {
	return contracts.MemoryVerb{
		Cmd: contracts.New("memory", "restore").
			Help("cli.help.cmd.memory.restore").
			Param("key", "cli.help.param.memory.restore.key", true).
			Param("force", "cli.help.param.memory.restore.force", false).
			Access(contracts.ResourceFolder, contracts.LevelWrite).
			Do(nil),
		Run: restoreMemory,
	}
}

func restoreMemory(ctx context.Context, mem contracts.Memory, input contracts.Input) (contracts.Result, error) {
	key := input.Get("key")
	if _, err := Restore(ctx, mem, key, Force(input.Bool("force"))); err != nil {
		return contracts.Result{}, err
	}
	return contracts.NoticeResult(keyNotice(contracts.CodeMemoryRestored, key)), nil
}

func skillApproveVerb() contracts.MemoryVerb {
	return contracts.MemoryVerb{
		Cmd: contracts.New("skill", "approve").
			Help("cli.help.cmd.skill.approve").
			Param("key", "cli.help.param.skill.approve.key", true).
			Param("revoke", "cli.help.param.skill.approve.revoke", false).
			Access(contracts.ResourceFolder, contracts.LevelAdmin).
			Do(nil),
		Run: approveSkill,
	}
}

func approveSkill(ctx context.Context, mem contracts.Memory, input contracts.Input) (contracts.Result, error) {
	key := input.Get("key")
	if input.Bool("revoke") {
		if err := ApproveSkill(ctx, mem, key, false); err != nil {
			return contracts.Result{}, err
		}
		return contracts.NoticeResult(keyNotice(contracts.CodeSkillRevoked, key)), nil
	}
	if err := ApproveSkill(ctx, mem, key, true); err != nil {
		return contracts.Result{}, err
	}
	return contracts.NoticeResult(keyNotice(contracts.CodeSkillApproved, key)), nil
}

func keyNotice(code contracts.Code, key string) contracts.Notice {
	return contracts.Notice{Code: code, Args: []contracts.Arg{contracts.Text("Key", key)}}
}
