package orchestrator

import (
	"context"
	"embed"
	"errors"
	"fmt"

	contracts "github.com/Herrscherd/herrscher-contracts"
	"github.com/Herrscherd/herrscher-contracts/command"
	"github.com/Herrscherd/herrscher-contracts/memory"
	"github.com/Herrscherd/herrscher-contracts/plugin"
)

//go:embed en.json fr.json
var messages embed.FS

func memoryCommands(lend plugin.MemoryLender) ([]command.FamilyNode, error) {
	names, err := parseNames("memory", "restore", "skill", "approve", "reject")
	if err != nil {
		return nil, err
	}
	memoryName, restore, skill, approve, reject := names[0], names[1], names[2], names[3], names[4]
	return []command.FamilyNode{
		command.Family(memoryName, contracts.RoleOperator,
			command.Leaf(restore, contracts.EffectWrite, lent(lend, restoreMemory)).
				Help("cli.help.cmd.memory.restore").
				Param("key", "cli.help.param.memory.restore.key", true).
				Param("force", "cli.help.param.memory.restore.force", false).
				Access(contracts.ResourceFolder)),
		command.Family(skill, contracts.RoleOperator,
			command.Leaf(approve, contracts.EffectAdmin, lent(lend, approveSkill)).
				Help("cli.help.cmd.skill.approve").
				Param("key", "cli.help.param.skill.approve.key", true).
				Param("revoke", "cli.help.param.skill.approve.revoke", false).
				Access(contracts.ResourceFolder),
			command.Leaf(reject, contracts.EffectAdmin, lent(lend, rejectSkill)).
				Help("cli.help.cmd.skill.reject").
				Param("key", "cli.help.param.skill.reject.key", true).
				Access(contracts.ResourceFolder)),
	}, nil
}

func parseNames(texts ...string) ([]command.Name, error) {
	names := make([]command.Name, 0, len(texts))
	for _, text := range texts {
		name, err := command.ParseName(text)
		if err != nil {
			return nil, fmt.Errorf("memory command name %q: %w", text, err)
		}
		names = append(names, name)
	}
	return names, nil
}

type memoryRun func(context.Context, memory.Memory, command.Input) (contracts.Result, error)

func lent(lend plugin.MemoryLender, run memoryRun) func(context.Context, command.Input) (contracts.Result, error) {
	return func(ctx context.Context, input command.Input) (contracts.Result, error) {
		return lend(ctx, func(mem memory.Memory) (contracts.Result, error) {
			return run(ctx, mem, input)
		})
	}
}

func restoreMemory(ctx context.Context, mem memory.Memory, input command.Input) (contracts.Result, error) {
	key := input.Get("key")
	if _, err := Restore(ctx, mem, key, Force(input.Bool("force"))); err != nil {
		return contracts.Result{}, err
	}
	return contracts.NoticeResult(keyNotice(contracts.CodeMemoryRestored, key)), nil
}

func approveSkill(ctx context.Context, mem memory.Memory, input command.Input) (contracts.Result, error) {
	key := input.Get("key")
	if input.Bool("revoke") {
		if err := ApproveSkill(ctx, mem, key, false); err != nil {
			return contracts.Result{}, approvalFailure(err)
		}
		return contracts.NoticeResult(keyNotice(contracts.CodeSkillRevoked, key)), nil
	}
	if err := ApproveSkill(ctx, mem, key, true); err != nil {
		return contracts.Result{}, approvalFailure(err)
	}
	return contracts.NoticeResult(keyNotice(contracts.CodeSkillApproved, key)), nil
}

func rejectSkill(ctx context.Context, mem memory.Memory, input command.Input) (contracts.Result, error) {
	key := input.Get("key")
	if err := RejectSkill(ctx, mem, key); err != nil {
		return contracts.Result{}, approvalFailure(err)
	}
	return contracts.NoticeResult(keyNotice(contracts.CodeSkillRejected, key)), nil
}

const unexpectedDetail = "Detail"

type unexpectedError struct {
	cause error
}

func (e unexpectedError) Error() string {
	return e.cause.Error()
}

func (e unexpectedError) Unwrap() error {
	return e.cause
}

func (e unexpectedError) Notice() contracts.Notice {
	return contracts.Notice{Code: contracts.CodeUnexpected, Args: []contracts.Arg{contracts.Text(unexpectedDetail, e.cause.Error())}}
}

func approvalFailure(err error) error {
	if _, typed := errors.AsType[contracts.NoticeError](err); typed {
		return err
	}
	return unexpectedError{cause: err}
}

func keyNotice(code contracts.Code, key string) contracts.Notice {
	return contracts.Notice{Code: code, Args: []contracts.Arg{contracts.Text("Key", key)}}
}
