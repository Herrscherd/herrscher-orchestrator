package orchestrator

import contracts "github.com/Herrscherd/herrscher-contracts"

func setupDeclaration() *contracts.SetupDeclaration {
	return &contracts.SetupDeclaration{
		Module:      "github.com/Herrscherd/herrscher-orchestrator",
		About:       "basic.setup.about",
		Recommended: true,
	}
}
