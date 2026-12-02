package orchestrator

import (
	"context"
	"math"
	"strings"

	contracts "github.com/Herrscherd/herrscher-contracts"
)

const bytesPerToken = 4

var _ contracts.MessageContext = (*Curator)(nil)

// ContextFor returns the memory block for message, framed as Context frames it: the
// nodes recalled for message, most relevant first, stand in for the digest, and the
// pending results of the last <recall> are delivered once. The whole block, preamble
// included, is estimated within maxTokens, and only the recalled nodes are cut, at a
// line boundary. It returns the empty string when message is blank, when nothing is
// recalled or pending, when the framing alone exceeds the cap, or when the recall
// fails. A cap below the framing is logged as a warning and a failed recall is logged
// as a best-effort step; neither fails the turn, and the pending results are kept for
// a later call.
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
	return c.frameWithin(recalledLines(hits), tokenBudget(maxTokens))
}

func tokenBudget(maxTokens int) int {
	if maxTokens > math.MaxInt/bytesPerToken {
		return math.MaxInt
	}
	return maxTokens * bytesPerToken
}

type digestLine struct {
	text    string
	heading bool
}

func recalledLines(nodes []contracts.Node) []digestLine {
	var lines []digestLine
	for _, node := range nodes {
		if title := oneline(node.Title, maxContentChars); title != "" {
			lines = append(lines, digestLine{text: "## " + defang(title), heading: true})
		}
		if body := strings.TrimSpace(node.Body); body != "" {
			for _, line := range strings.Split(defang(body), "\n") {
				lines = append(lines, digestLine{text: line})
			}
		}
	}
	return lines
}

func (c *Curator) frameWithin(lines []digestLine, limit int) string {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	pending := c.pending
	if len(lines) == 0 && len(pending) == 0 {
		return ""
	}
	fixed := c.renderFrame("", pending)
	if len(fixed) > limit {
		c.logCapBelowFraming(limit, len(fixed))
		return ""
	}
	digest := fitLines(lines, limit-len(fixed)-len(digestSeparator))
	if digest == "" && len(pending) == 0 {
		return ""
	}
	c.pending = nil
	return c.renderFrame(digest, pending)
}

func (c *Curator) logCapBelowFraming(capBytes, framingBytes int) {
	c.log.Warn("memory: message context cap below the memory framing", "cap_bytes", capBytes, "framing_bytes", framingBytes)
}

func fitLines(lines []digestLine, room int) string {
	if room <= 0 {
		return ""
	}
	size, kept := 0, 0
	for index, line := range lines {
		next := size + len(line.text)
		if index > 0 {
			next++
		}
		if next > room {
			break
		}
		size, kept = next, index+1
	}
	for kept > 0 && lines[kept-1].heading {
		kept--
	}
	texts := make([]string, kept)
	for index := range texts {
		texts[index] = lines[index].text
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}
