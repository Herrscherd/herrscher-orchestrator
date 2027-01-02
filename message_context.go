package orchestrator

import (
	"context"
	"math"
	"strings"

	"github.com/Herrscherd/herrscher-contracts/memory"
)

const bytesPerToken = 4

const lineBreak = "\n"

var (
	_ memory.MessageContext = (*Curator)(nil)
	_ memory.LimitedContext = (*Curator)(nil)
)

// ContextFor returns the memory block for message, framed as Context frames it: the
// nodes recalled for message, most relevant first, stand in for the digest, and the
// pending results of the last <recall> are delivered once. The whole block, preamble
// included, is estimated within maxTokens. Recalled nodes and pending results are cut
// at a line boundary, and the pending results are drained once a frame is built, even
// when none of them fits; a pending line larger than the room left is dropped whole.
// It returns the empty string when message is blank, when nothing is recalled or
// pending, when the framing alone exceeds the cap, or when the recall fails. A cap below
// the framing is logged as a warning and keeps the pending results for a later call; a
// failed recall is logged as a best-effort step and never fails the turn.
func (c *Curator) ContextFor(ctx context.Context, message string, maxTokens int) string {
	text, _ := c.ContextForWithItems(ctx, message, maxTokens)
	return text
}

// ContextForWithItems is ContextFor with the nodes its block carries: a node is written and counted once, even when the search and the pending results both return it, and it counts when at least one of its lines is written, even if the cap cut its remaining lines.
func (c *Curator) ContextForWithItems(ctx context.Context, message string, maxTokens int) (string, []memory.Node) {
	if maxTokens <= 0 {
		return "", nil
	}
	return c.ContextForWithin(ctx, message, memory.RecallLimit{Tokens: maxTokens})
}

// ContextForWithin is ContextForWithItems with the number of memories looked up: a limit without Items looks up recallK of them, and a limit without Tokens leaves the block uncapped.
func (c *Curator) ContextForWithin(ctx context.Context, message string, limit memory.RecallLimit) (string, []memory.Node) {
	message = strings.TrimSpace(message)
	if c.mem == nil || message == "" {
		return "", nil
	}
	hits, err := c.search(ctx, message, lookedUp(limit.Items))
	if err != nil {
		c.logFailure("memory: message context failed", err)
		return "", nil
	}
	return c.frameWithin(recalledLines(make(nodeSet).takeNew(hits)), blockCap(limit.Tokens))
}

func lookedUp(items int) int {
	if items <= 0 {
		return recallK
	}
	return items
}

func blockCap(tokens int) int {
	if tokens <= 0 {
		return math.MaxInt
	}
	return tokenBudget(tokens)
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
	source  *memory.Node
}

func recalledLines(nodes []memory.Node) []digestLine {
	var lines []digestLine
	for _, node := range nodes {
		if title := oneline(node.Title, maxContentChars); title != "" {
			lines = append(lines, digestLine{text: "## " + defang(title), heading: true, source: &node})
		}
		if body := strings.TrimSpace(node.Body); body != "" {
			for _, line := range strings.Split(defang(body), "\n") {
				lines = append(lines, digestLine{text: line, source: &node})
			}
		}
	}
	return lines
}

func writtenNodes(lines []digestLine) []memory.Node {
	var nodes []memory.Node
	var last *memory.Node
	for _, line := range lines {
		if line.source != last {
			nodes = append(nodes, *line.source)
			last = line.source
		}
	}
	return nodes
}

type nodeSet map[string]bool

func newNodeSet(nodes []memory.Node) nodeSet {
	set := make(nodeSet, len(nodes))
	for _, node := range nodes {
		set[node.Key] = true
	}
	return set
}

func (s nodeSet) add(node memory.Node) bool {
	if s[node.Key] {
		return false
	}
	s[node.Key] = true
	return true
}

func (s nodeSet) takeNew(nodes []memory.Node) []memory.Node {
	var fresh []memory.Node
	for _, node := range nodes {
		if s.add(node) {
			fresh = append(fresh, node)
		}
	}
	return fresh
}

func withoutNodes(lines []digestLine, nodes []memory.Node) []digestLine {
	written := newNodeSet(nodes)
	var rest []digestLine
	for _, line := range lines {
		if !written[line.source.Key] {
			rest = append(rest, line)
		}
	}
	return rest
}

type frameReport struct {
	belowFraming bool
	framingBytes int
	pendingTotal int
	pendingKept  int
	squeezed     bool
	recallAlone  int
	recallKept   int
	recallTotal  int
	written      []memory.Node
}

func (c *Curator) frameWithin(lines []digestLine, limit int) (string, []memory.Node) {
	c.pendingMu.Lock()
	frame, report := c.frameLocked(lines, limit)
	c.pendingMu.Unlock()
	if report.belowFraming {
		c.logCapBelowFraming(limit, report.framingBytes)
	}
	if report.pendingKept < report.pendingTotal {
		c.logPendingCut(limit, report.pendingKept, report.pendingTotal)
	}
	if report.squeezed {
		c.logRecallSqueezed(limit, report)
	}
	return frame, report.written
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
	kept := terminatedWithin(recalled, limit-framing-len(digestSeparator+pendingHeading))
	block := terminate(kept)
	c.pending = nil
	if len(kept) > 0 {
		lines = withoutNodes(lines, writtenNodes(kept))
	}
	framed := c.renderFrame("", block)
	fitted := joinedWithin(lines, limit-len(framed)-len(digestSeparator))
	report := frameReport{
		pendingTotal: len(recalled),
		pendingKept:  len(kept),
		recallKept:   len(fitted),
		recallTotal:  len(lines),
	}
	if block != "" {
		alone := joinedWithin(lines, limit-framing-len(digestSeparator))
		report.recallAlone = len(alone)
		report.squeezed = len(alone) > len(fitted)
	}
	digest := joinLines(fitted)
	if digest == "" && block == "" {
		return "", report
	}
	report.written = append(writtenNodes(fitted), writtenNodes(kept)...)
	return c.renderFrame(digest, block), report
}

func (c *Curator) logCapBelowFraming(capBytes, framingBytes int) {
	c.log.Warn("memory: message context cap below the memory framing", "cap_bytes", capBytes, "framing_bytes", framingBytes)
}

func (c *Curator) logPendingCut(capBytes, keptLines, totalLines int) {
	c.log.Warn("memory: pending recall results cut to the message context cap", "cap_bytes", capBytes, "kept_lines", keptLines, "total_lines", totalLines)
}

func (c *Curator) logRecallSqueezed(capBytes int, report frameReport) {
	c.log.Info("memory: pending recall results squeezed the message recall", "cap_bytes", capBytes, "recall_lines_alone", report.recallAlone, "recall_lines_kept", report.recallKept, "recall_lines_total", report.recallTotal)
}

func joinLines(lines []digestLine) string {
	var texts []string
	for _, line := range lines {
		texts = append(texts, line.text)
	}
	return strings.TrimSpace(strings.Join(texts, lineBreak))
}

func joinedWithin(lines []digestLine, room int) []digestLine {
	if room <= 0 {
		return nil
	}
	return terminatedWithin(lines, room+len(lineBreak))
}

func terminatedWithin(lines []digestLine, room int) []digestLine {
	size, kept := 0, 0
	for index, line := range lines {
		size += len(line.text) + len(lineBreak)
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
		builder.WriteString(lineBreak)
	}
	return builder.String()
}
