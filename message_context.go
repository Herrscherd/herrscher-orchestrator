package orchestrator

import (
	"context"
	"strings"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

const bytesPerToken = 4

var _ contracts.MessageContext = (*Curator)(nil)

// ContextFor returns the memory recalled for message, estimated within maxTokens
// and most relevant first. It returns the empty string when message is blank, when
// nothing is recalled, or when the recall fails; a failed recall is logged and
// never fails the turn.
func (c *Curator) ContextFor(ctx context.Context, message string, maxTokens int) string {
	message = strings.TrimSpace(message)
	if c.mem == nil || message == "" || maxTokens <= 0 {
		return ""
	}
	hits, err := c.search(ctx, message)
	if err != nil {
		c.logFailure("memory: message context failed", err)
		return ""
	}
	var builder strings.Builder
	for _, node := range hits {
		writeNode(&builder, node)
	}
	return fitTokens(strings.TrimSpace(builder.String()), maxTokens)
}

func fitTokens(text string, maxTokens int) string {
	if maxTokens >= len(text) {
		return text
	}
	limit := maxTokens * bytesPerToken
	if len(text) <= limit {
		return text
	}
	cut := strings.LastIndexByte(text[:limit+1], '\n')
	if cut < 0 {
		return ""
	}
	kept := strings.TrimSpace(text[:cut])
	lastLineStart := strings.LastIndexByte(kept, '\n') + 1
	if !strings.HasPrefix(kept[lastLineStart:], "## ") {
		return kept
	}
	return strings.TrimSpace(kept[:lastLineStart])
}
