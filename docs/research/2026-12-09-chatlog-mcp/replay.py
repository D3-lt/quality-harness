# /// script
# requires-python = ">=3.13,<3.14"
# dependencies = ["mcp==1.26.0"]
# ///
"""Measure the same synthetic chatlog query in process and through MCP stdio."""
import asyncio
import json
import statistics
import sys
import tempfile
from pathlib import Path
from time import perf_counter_ns

from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client
from mcp.server.fastmcp import FastMCP

# IDs are ordered by append time. A reply can cite a message without repeating its words.
MESSAGES = [
    (1, "build", "For amber, hold the rollout.", None),
    (2, "build", "The smoke check passed on Linux.", None),
    (3, "build", "Rollback window is two hours.", None),
    (4, "build", "We recorded that window in the runbook.", 3),
    (5, "build", "Approved handoff for the on-call engineer.", 4),
    (6, "build", "Correction for amber: ship on Friday.", 1),
    (7, "mobile", "For amber, ship on Sunday.", None),
    (8, "mobile", "Dépôt communiqué au client.", None),
    (9, "build", "Imported pointer to the dépôt message.", 8),
    (10, "build", "The rollout owner is Morgan.", None),
]
# The oracle names the entire ordered result, including empty results.
# question / room / literal / inclusive ID cutoff / reply depth / expected IDs
CASES = [
    ("latest correction", "build", "amber", 10000, 1, [6, 1]),
    ("earlier state", "build", "amber", 5, 1, [1]),
    ("other room", "mobile", "amber", 10, 0, [7]),
    ("two-hop rationale", "build", "approved handoff", 10, 2, [5, 4, 3]),
    ("depth bound", "build", "approved handoff", 10, 1, [5, 4]),
    ("foreign parent", "build", "imported pointer", 10, 2, [9]),
    ("Unicode lookup", "mobile", "DÉPÔT", 10, 0, [8]),
    ("no match", "build", "ultraviolet", 10000, 2, []),
    ("newest two", "build", "rollout", 10000, 0, None),
]


def encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def fixture(padding):
    rows = list(MESSAGES)
    for i in range(padding):
        room = ("build", "support", "mobile")[i % 3]
        rows.append((11 + i, room, f"Routine rollout check {i} completed.", None))
    return "".join(encode(dict(id=n, room=r, text=t, reply_to=p)) + "\n" for n, r, t, p in rows)


def lookup(rows, room, term, through, depth):
    """Return up to two newest literal matches in a room and their earlier reply ancestors."""
    if not term or not 0 <= depth <= 2:
        raise ValueError("Supply a nonempty term and a reply depth from 0 to 2")
    visible = {r["id"]: r for r in rows if r["room"] == room and r["id"] <= through}
    needle = term.casefold()
    matches = [r for r in reversed(visible.values()) if needle in r["text"].casefold()]
    found = {}
    for row in matches[:2]:
        for _ in range(depth + 1):
            found[row["id"]] = row
            parent = visible.get(row["reply_to"])
            if parent is None or parent["id"] >= row["id"]:
                break
            row = parent
    return encode(list(found.values()))


def read_rows(path):
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines()]


def serve(path):
    server = FastMCP("chatlog-trial", log_level="ERROR")

    @server.tool(structured_output=False)
    def chatlog_lookup(room: str, term: str, through: int, depth: int) -> str:
        """Read the newest two literal matches up to an inclusive ID and follow 0–2 earlier replies within the room."""
        return lookup(read_rows(path), room, term, through, depth)

    server.run(transport="stdio")


def newest_rollouts(padding):
    # The padding contributes a build-room rollout at offsets 0, 3, 6, ...
    recent = list(range(11, 11 + padding, 3))
    return (recent[::-1] + [10, 1])[:2]


async def compare(path, padding):
    full = path.read_bytes()
    rows = read_rows(path)
    source = {r["id"]: r for r in rows}
    client = StdioServerParameters(command=sys.executable, args=[__file__, "serve", str(path)])
    calls = len(CASES)
    direct_times, mcp_times = [], []
    selected_bytes = mcp_bytes = literal_bytes = result_bytes = literal_complete = 0
    start = perf_counter_ns()
    async with stdio_client(client) as (read, write), ClientSession(read, write) as session:
        await session.initialize()
        listing = await session.list_tools()
        ready_ms = (perf_counter_ns() - start) / 1e6
        if [t.name for t in listing.tools] != ["chatlog_lookup"]:
            raise ValueError("Unexpected tool listing")
        schema_bytes = len(listing.model_dump_json(by_alias=True, exclude_none=True).encode())
        for label, room, term, through, depth, expected in CASES:
            if expected is None:
                expected = newest_rollouts(padding)
            args = dict(room=room, term=term, through=through, depth=depth)
            t = perf_counter_ns()
            direct = lookup(read_rows(path), **args)
            direct_times.append((perf_counter_ns() - t) / 1e3)
            t = perf_counter_ns()
            reply = await session.call_tool("chatlog_lookup", args)
            mcp_times.append((perf_counter_ns() - t) / 1e3)
            if reply.isError or len(reply.content) != 1 or reply.content[0].type != "text":
                raise ValueError(f"{label}: expected exactly one text result")
            if reply.content[0].text != direct or json.loads(direct) != [source[n] for n in expected]:
                raise ValueError(f"{label}: direct/MCP or source evidence differed from oracle")
            selected_bytes += len(direct.encode())
            mcp_bytes += len(reply.content[0].text.encode())
            result_bytes += len(reply.model_dump_json(by_alias=True, exclude_none=True).encode())

            # A local user can search the file. This control also respects room and cutoff.
            hits = [r for r in rows if r["room"] == room and r["id"] <= through
                    and term.casefold() in r["text"].casefold()]
            literal_bytes += sum(len(encode(r).encode()) + 1 for r in hits)
            literal_complete += set(expected).issubset({r["id"] for r in hits})

        bad = await session.call_tool("chatlog_lookup", dict(room="build", term="amber", through=10, depth=3))
        if not bad.isError:
            raise ValueError("Invalid depth returned a successful result")

        # A writer appends while the original stdio session is still open.
        new_id = len(rows) + 1
        new = dict(id=new_id, room="build", text="New amber decision: pause.", reply_to=6)
        with path.open("ab") as stream:
            stream.write((encode(new) + "\n").encode())
        args = dict(room="build", term="amber", through=new_id, depth=1)
        direct = lookup(read_rows(path), **args)
        after = await session.call_tool("chatlog_lookup", args)
        if json.loads(direct) != [new, source[6], source[1]]:
            raise ValueError("Direct lookup missed the live correction or its history")
        if after.isError or len(after.content) != 1 or after.content[0].text != direct:
            raise ValueError("MCP lookup missed the live correction or its history")
    return dict(records=len(rows), queries=calls, full_file_once=len(full),
                literal_bytes=literal_bytes, literal_with_all_evidence=literal_complete,
                direct_bytes=selected_bytes, mcp_text_bytes=mcp_bytes, live_append_verified=True,
                mcp_result_object_bytes=result_bytes, tool_listing_bytes=schema_bytes,
                startup_to_discovery_ms=round(ready_ms, 1),
                direct_median_us=round(statistics.median(direct_times), 1),
                mcp_median_us=round(statistics.median(mcp_times), 1))


async def main():
    with tempfile.TemporaryDirectory(prefix="qh-chatlog-") as directory:
        path = Path(directory) / "chat.jsonl"
        for padding in (0, 32, 512):
            path.write_bytes(fixture(padding).encode())
            print(encode(await compare(path, padding)), flush=True)


if __name__ == "__main__":
    if len(sys.argv) == 3 and sys.argv[1] == "serve":
        serve(Path(sys.argv[2]))
    else:
        asyncio.run(main())
