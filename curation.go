package orchestrator

import (
	"context"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

type curation struct{}

func (curation) Restore(ctx context.Context, mem contracts.Memory, key string, force bool) (string, error) {
	return Restore(ctx, mem, key, Force(force))
}

func (curation) ApproveSkill(ctx context.Context, mem contracts.Memory, key string, approve bool) error {
	return ApproveSkill(ctx, mem, key, approve)
}

func (curation) Approved(n contracts.Node) bool {
	return n.Meta[MetaApproved] != ""
}
