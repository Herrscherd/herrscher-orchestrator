# herrscher-orchestrator

**The conversation-policy edge.** It decides how a turn is run: it primes the
prompt with a background block recalled from Memory, records the turn as a
bounded rolling transcript on the session node, and curates that memory over
time.

It is a pure plugin, with no `main`. It self-registers from `init()`, and the
host enables it with a blank import plus a rebuild.

Category: orchestrator (`contracts.CategoryOrchestrator`, `Kind: "basic"`).
Ports: `memory.Orchestrator`, which embeds `memory.CurationHook`, and
`memory.TurnReactor`. Status: live.

## Install

```bash
herrscher plugin add github.com/Herrscherd/herrscher-orchestrator
```

## Configuration

The host supplies these directly. They have no environment binding.

| Key | What it is |
|---|---|
| `session` | the session this orchestrator runs for |
| `memory.project` | the shared project scope |
| `memory.agent` | the private agent scope |
| `memory.extractor` | the registered extractor to run, if any; `default` takes the first registered one by name |
| `memory.journal` | the call journal to extract from |
| `memory.consolidate-every` | how often consolidation runs |

The declared settings are all optional, and each has an environment binding.

| Setting | Environment | Default |
|---|---|---|
| `stale-days` | `AGENT_STALE_DAYS` | `30` |
| `archive-days` | `AGENT_ARCHIVE_DAYS` | `90` |
| `merge-min-nodes` | `MEMORY_MERGE_MIN` | `0`, off |
| `merge-target` | `MEMORY_MERGE_TARGET` | `stale` |
| `merge-max` | `MEMORY_MERGE_MAX` | `40` |
| `report-enabled` | `MEMORY_REPORT_ENABLED` | `true` |
| `report-prefix` | `MEMORY_REPORT_PREFIX` | `reports/` |
| `promote-min-age-days` | `MEMORY_PROMOTE_MIN_AGE_DAYS` | `0`, off |
| `idle-days` | `MEMORY_IDLE_DAYS` | `0`, off |
| `idle-hours` | `MEMORY_IDLE_HOURS` | `2` |
| `raw-archive` | `MEMORY_RAW_ARCHIVE` | off |

## Two shapes, one plugin

The factory returns a `Curator` by default: transcript continuity only, with
`Consolidate` a no-op.

When `memory.extractor` names an `Extractor` that was registered via
`orchestrator.RegisterExtractor(name, ex)`, from an `init()` plugged in by blank
import, the factory returns a `Learner` instead. A `Learner` runs the extractor
over the call journal plus the transcript, and persists facts in the shared
project scope and skills in the private agent scope.

This package ships no extractor, so an unconfigured host gets the `Curator`.

Only `Learner` honours the merge, report, promote, idle and raw-archive settings.
The idle trigger also needs the host to call `Learner.Start(ctx)`.

## Marker round trip

`React` handles two in-band markers the model may emit, and strips them from the
reply. `<remember>fact</remember>` stores the fact durably.
`<recall>query</recall>` searches memory and surfaces the hits in the *next*
`Context`.

Every `Context` returns a `<memory>` block carrying a short preamble that
advertises this, so it is never `""`. The one exception is a nil Memory, which is
valid and degrades to answering without continuity.

## Security

Recalled titles and bodies are attacker-controlled, since shared project memory is
multi-writer. Everywhere memory text enters a block (`Context`, `ContextFor` and
the `<recall>` results), the `→` transcript separator is defanged to `->`, and
any `<memory>` or `</memory>` tag, in any letter case and with any spaces around `<` and `/`, is escaped to
`&lt;memory&gt;` or `&lt;/memory&gt;`. Recalled text therefore cannot close or
reopen the memory block early. Content is capped at 100 runes, replies at 200,
and the transcript at 20 turns.

## Message context

`ContextFor` implements the optional `memory.MessageContext` capability. It
recalls memory for the message being answered, most relevant first, and frames
the result exactly as `Context` does: the same `<memory>` block, preamble and
`<recall>` instructions, with the recalled nodes standing in for the digest. The
pending results of the last `<recall>` are delivered once and then drained, as
`Context` does.

`ContextForWithin` implements `memory.LimitedContext`: the same block, with the
number of memories looked up. Without `Items` it looks up five, as `ContextFor`
does, and without `Tokens` the block is not capped.

The whole framed block, preamble included, is estimated at four bytes per token
and kept within `maxTokens`. The pending results take the room first, then the
recalled nodes fill what is left. Both are cut at a line boundary, so a UTF-8
rune is never split, and a heading left alone at a cut is dropped. The host calls
it when an agent has a memory budget; without it, the host cuts the fixed
`Context` digest instead.

It returns `""` for a blank message, a non-positive cap, a nil memory, when
nothing is recalled and nothing is pending, or when the recall fails (logged as a
best-effort step, never failing the turn). When the framing alone exceeds the
cap, it returns `""`, keeps the pending results, and logs a warning with
`cap_bytes` and `framing_bytes` (`memory: message context cap below the memory
framing`), so an operator can see why the memory is missing.

When the pending results do not all fit, the cut is logged at warning level
(`memory: pending recall results cut to the message context cap`, with
`kept_lines` and `total_lines`) and the pending results are drained all the same,
so one oversized recall cannot block the session. A single pending line larger
than the room left is dropped whole, so a cut that keeps no line logs
`kept_lines=0`, and the pending results are still drained without delivery. A
failed recall, unlike a cut, keeps the pending results for a later call.

The pending results take the room before the recalled nodes. When they leave the
targeted recall with fewer lines than it would have had alone, the squeeze is
logged at info level (`memory: pending recall results squeezed the message
recall`, with `cap_bytes`, `recall_lines_alone`, `recall_lines_kept` and
`recall_lines_total`). The counts are lines of the framed text, not nodes.
`Learner` inherits the method from `Curator`.

The pending results are guarded by a mutex that covers every read and write of
them (recall, pending-full check, queue, frame and drain). Logs are written after
the lock is released. `Context`, `ContextFor` and `React` may therefore be called
concurrently on one `Curator`. The token budget saturates instead of overflowing,
so a very large `maxTokens` is still a valid cap.

## Further reading

- [Herrscher docs](https://github.com/Herrscherd/herrscher-docs), page
  `plugins/orchestrator`
- [contracts](https://github.com/Herrscherd/herrscher-contracts), for the port
  signatures
