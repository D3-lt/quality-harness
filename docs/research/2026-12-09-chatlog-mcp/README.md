# When is it worth looking up a chatlog through MCP?

We ran the upstream Chatlog binary through its own MCP server, CLI and Unix socket, then used a separate adapter to measure the cost of the transport with identical results. Both experiments used synthetic data. The clearest use for the graph was a question whose answer depends on which task you mean. Plain full-text search was both sufficient and smaller for the three unambiguous queries.

## Upstream Chatlog

The [upstream replay](chatlog.py) ingested one synthetic exchange, then created 37 notes and 36 links in an isolated database. CLI search and MCP `chat_search` returned the same hit. `chat_get` retrieved the original two-hour rollback instruction. All graph calls started from one known task. The local server used SQLite full-text ranking with no embedder or model reranker. The source and graph semantics are pinned to [Chatlog f88971b](https://github.com/atvirokodosprendimai/chatlog/blob/f88971bccf11544c9b58ca9c89ef749628815737/docs/kv-walk.md).

| Lookup on the initial graph | Evidence returned | MCP result text per query in one run |
| --- | --- | ---: |
| `kv_read(follow=5)` | All 36 reachable notes | 4,991 B |
| Same walk, `limit=1` | First neighbour, the procedure index | 345 B |
| Same walk, literal term as `context`, `limit=1` | Correct note for escalation, rollback and checksum | 560–575 B |
| `kv_search(mode="fts", limit=1)` | Same three answers from their literal terms | 156–170 B |

The upstream responses contain runtime metadata, so byte counts can vary slightly across replays.

Posting the same ranked queries directly to the Unix socket returned the same expected keys and evidence. The open MCP session picked up a correction to one hour. We then added a rehearsal with a three-day rollback. A flat search for “rollback” returned both candidate notes with `limit=2`. Starting the walk from the release or rehearsal task returned just its own rule with `limit=1`. The fixture supplies the task and authors its links in advance.

A word absent from every note produced no flat search hits. The ranked walk still returned the procedure index. A client using the walk as a search result would need to check the cited text. The upstream server also supplied 1,497 bytes of initialization instructions. Its serialized tool listing occupied 15,728 bytes. Host-specific loading and model billing were outside this test.

## Controlled transport comparison

Nine queries against a 522-message synthetic log returned 1,100 bytes of evidence. A direct lookup and the same lookup over MCP returned identical text on every query. A single read of the entire log cost 46,191 bytes. On the ten-message fixture the whole conversation fit in 822 bytes, less than the 1,081 bytes returned across nine lookups. A client with a shell can make the same selection locally. MCP makes that selection callable by a client that only has tools.

### Results

All sizes below are UTF-8 bytes. The full log is charged **once** for the whole batch. The three query columns sum the text returned across nine calls, including repeated messages. The literal-search control matches text within the same room and inclusive message ID cutoff.

| Messages | Full JSONL once | All literal matches | Direct bounded lookup | MCP bounded lookup |
| ---: | ---: | ---: | ---: | ---: |
| 10 | 822 | 820 | 1,081 | 1,081 |
| 42 | 3,596 | 1,762 | 1,096 | 1,096 |
| 522 | 46,191 | 15,800 | 1,100 | 1,100 |

Both bounded readers returned exactly the expected source records in order for all 27 cases. Literal search returned every required record on seven of nine queries at each size. The two misses asked about the same handoff at different depths. The first hop reached a runbook reference. The second reached the message specifying the two-hour rollback window. A shell user could also follow those IDs with additional searches.

On the largest fixture, serializing the nine MCP result objects produced 1,751 bytes. Serializing the tool listing added 457 bytes once. These numbers include the SDK's result fields and JSON escaping. Request bodies, JSON-RPC framing, model tokens and client display choices are outside the count.

In one local run on macOS/arm64 with Python 3.13, the three stdio servers took 153–164 ms each from launch through tool discovery, after the client had imported the SDK. At 522 records the median of nine direct reads was 0.34 ms. The median MCP call was 0.86 ms. Both paths reread the same local file per call. Each direct call ran first. Timing describes this run only.

## What was exercised

The fixture includes a corrected decision, another room with a conflicting decision, a historical cutoff, two linked replies, a reference across rooms, a Unicode lookup and a missing term. The bounded reader selects up to two newest matches and follows up to two earlier replies within the specified room. The extra rows are repetitive status messages. A single broad query accounts for most of the growth in literal matches. The test harness supplies the query arguments and checks the evidence IDs and full source records. It does not evaluate whether an agent chooses the right query or writes a correct answer.

A separate check appends a correction **after** initialization and queries again in the same MCP session. A startup-only snapshot failed this check. Rereading the file surfaced the new decision and its history in all three sessions. An invalid reply depth also produced a tool error in each session. These probes are excluded from the byte and timing totals above.

## Replay

From the QH repository root on macOS or Linux, build the pinned upstream binary with Go 1.26.6 or later. The upstream replay uses curl with Unix socket support and `--json`. Its server, SQLite database, generated exchange and notes are temporary. The first run downloads the declared research dependencies.

```sh
trial=docs/research/2026-12-09-chatlog-mcp
scratch=$(mktemp -d)
git clone --quiet https://github.com/atvirokodosprendimai/chatlog.git "$scratch/src"
git -C "$scratch/src" checkout --quiet --detach f88971bccf11544c9b58ca9c89ef749628815737
(cd "$scratch/src" && go build -o "$scratch/chatlog" ./cmd/chatlog)
uv run --python 3.13 "$trial/chatlog.py" "$scratch/chatlog"
rm -rf "$scratch"
uv run --python 3.13 docs/research/2026-12-09-chatlog-mcp/replay.py
```

The separate [transport runner](replay.py) generates the three JSONL fixtures and starts a local stdio adapter for each size. Both runners exit on an evidence mismatch and use the [MCP Python SDK, v1.26.0](https://github.com/modelcontextprotocol/python-sdk/tree/v1.26.0). Answer quality on real conversations, the cost of writing and maintaining links, and time saved by an agent using either interface remain open.
