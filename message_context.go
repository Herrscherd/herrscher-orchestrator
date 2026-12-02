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
// included, is estimated within maxTokens. Recalled nodes and pending results are cut
// at a line boundary, and the pending results are drained once they are framed. It
// returns the empty string when message is blank, when nothing is recalled or pending,
// when the framing alone exceeds the cap, or when the recall fails. A cap below the
// framing is logged as a warning and keeps the pending results for a later call; a
// failed recall is logged as a best-effort step and never fails the turn.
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

type frameReport struct {
	belowFraming bool
	framingBytes int
	pendingTotal int
	pendingKept  int
}

func (c *Curator) frameWithin(lines []digestLine, limit int) string {
	c.pendingMu.Lock()
	frame, report := c.frameLocked(lines, limit)
	c.pendingMu.Unlock()
	if report.belowFraming {
		c.logCapBelowFraming(limit, report.framingBytes)
	}
	if report.pendingKept < report.pendingTotal {
		c.logPendingCut(limit, report.pendingKept, report.pendingTotal)
	}
	return frame
}

func (c *Curator) frameLocked(lines []digestLine, limit int) (string, frameReport) {
	pending := c.pending
	if len(lines) == 0 && len(pending) == 0 {
		return "", frameReport{}
	}
	framing := len(c.renderFrame("", ""))
	if framing > limit {
		return "", frameReport{belowFraming: true, framingBytes: framing}
	}
	recalled := recalledLines(pending)
	kept := prefixWithin(recalled, limit-framing-len(digestSeparator+pendingHeading))
	block := terminate(kept)
	c.pending = nil
	framed := c.renderFrame("", block)
	digest := fitLines(lines, limit-len(framed)-len(digestSeparator))
	report := frameReport{pendingTotal: len(recalled), pendingKept: len(kept)}
	if digest == "" && block == "" {
		return "", report
	}
	return c.renderFrame(digest, block), report
}

func (c *Curator) logCapBelowFraming(capBytes, framingBytes int) {
	c.log.Warn("memory: message context cap below the memory framing", "cap_bytes", capBytes, "framing_bytes", framingBytes)
}

func (c *Curator) logPendingCut(capBytes, keptLines, totalLines int) {
	c.log.Warn("memory: pending recall results cut to the message context cap", "cap_bytes", capBytes, "kept_lines", keptLines, "total_lines", totalLines)
}

func fitLines(lines []digestLine, room int) string {
	if room <= 0 {
		return ""
	}
	texts := make([]string, 0)
	for _, line := range prefixWithin(lines, room+1) {
		texts = append(texts, line.text)
	}
	return strings.TrimSpace(strings.Join(texts, "\n"))
}

func prefixWithin(lines []digestLine, room int) []digestLine {
	size, kept := 0, 0
	for index, line := range lines {
		size += len(line.text) + 1
		if size > room {
			break
		}
		kept = index + 1
	}
	if kept < len(lines) {
		for kept > 0 && lines[kept-1].heading {
			kept--
		}
	}
	return lines[:kept]
}

func terminate(lines []digestLine) string {
	var builder strings.Builder
	for _, line := range lines {
		builder.WriteString(line.text)
		builder.WriteByte('\n')
	}
	return builder.String()
}
