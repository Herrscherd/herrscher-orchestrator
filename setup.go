package orchestrator

import (
	"github.com/Herrscherd/herrscher-contracts/plugin"
)

func setupDeclaration() *plugin.SetupDeclaration {
	return &plugin.SetupDeclaration{
		Module:      "github.com/Herrscherd/herrscher-orchestrator",
		About:       "basic.setup.about",
		Recommended: true,
	}
}
