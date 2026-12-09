# /// script
# requires-python = ">=3.13,<3.14"
# dependencies = ["mcp==1.26.0"]
# ///
"""Exercise a supplied Chatlog binary through its shipped MCP, CLI and Unix socket."""
import asyncio
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

from mcp import ClientSession, StdioServerParameters
from mcp.client.stdio import stdio_client


def check(ok, message):
    if not ok:
        raise ValueError(message)


def run(argv, root, env):
    return subprocess.run(argv, cwd=root, env=env, check=True, capture_output=True,
                          text=True, timeout=15).stdout


async def call(session, name, args):
    result = await session.call_tool(name, args)
    check(not result.isError and len(result.content) == 1, f"{name}: {result.content}")
    text = result.content[0].text
    return json.loads(text), len(text.encode())


async def measure(binary, root, env):
    client = StdioServerParameters(command=binary, args=["mcp", "--channel", "off"], env=env, cwd=root)
    async with stdio_client(client) as (read, write), ClientSession(read, write) as session:
        init = await session.initialize()
        listing = await session.list_tools()
        tools = {t.name for t in listing.tools}
        check({"chat_search", "chat_get", "kv_write", "kv_link", "kv_read", "kv_search"} <= tools, "missing tool")
        cli = json.loads(run([binary, "search", "--json", "amberwindow"], root, env))
        search, _ = await call(session, "chat_search", {"query": "amberwindow"})
        check(len(search["hits"]) == 1 and search["hits"] == cli["hits"], "CLI/MCP hits differ")
        record, _ = await call(session, "chat_get", {"id": search["hits"][0]["id"]})
        check("two hours" in json.dumps(record), "retrieved exchange lacks source text")

        subjects = {"escalation": "Call the on-duty manager.", "rollback": "Allow two hours.",
                    "checksum": "Verify the signed manifest."}
        notes = {"task/start": "Release handoff", "index/notes": "Release procedures"}
        notes.update({f"note/{i:02}": f"Routine item {i}." for i in range(32)})
        notes.update({f"note/z-{q}": f"{q} procedure: {value}" for q, value in subjects.items()})
        await call(session, "kv_write", {"set": notes})
        links = [dict(s="task/start", p="see_also", o="index/notes")]
        links.extend(dict(s="index/notes", p="see_also", o=k) for k in notes if k.startswith("note/"))
        await call(session, "kv_link", {"add": links})
        query = dict(keys=["task/start"], project=env["CHATLOG_PROJECT"], follow=5)
        full, all_bytes = await call(session, "kv_read", query)
        expected = set(notes) - {"task/start"}
        check({r["key"] for r in full["reached"]} == expected, "full walk lost a note")
        first, first_bytes = await call(session, "kv_read", {**query, "limit": 1})
        check([r["key"] for r in first["reached"]] == ["index/notes"], "unexpected first neighbour")

        outcomes = []
        for term in subjects:
            args = {**query, "context": term, "limit": 1}
            ranked, size = await call(session, "kv_read", args)
            direct = json.loads(run(["curl", "-q", "--silent", "--show-error", "--fail",
                                     "--noproxy", "*", "--unix-socket", env["CHATLOG_SOCKET"],
                                     "--json", json.dumps(args), "http://localhost/kv/read"], root, env))
            key = "note/z-" + term
            for result in (direct, ranked):
                reached = result["reached"]
                check(result["ranked_by"] == "fts" and len(reached) == 1, f"{term}: ranking changed")
                check(reached[0]["key"] == key and reached[0]["head"] == notes[key], f"{term}: wrong evidence")
            flat, flat_bytes = await call(session, "kv_search", {"query": term, "mode": "fts", "limit": 1})
            check(len(flat) == 1 and flat[0]["key"] == key and flat[0]["value"] == notes[key], "flat search missed")
            outcomes.append({"term": term, "ranked_mcp_text_bytes": size, "flat_search_bytes": flat_bytes})
        await call(session, "kv_write", {"set": {"note/z-rollback": "rollback now takes one hour."}})
        updated, _ = await call(session, "kv_read", {**query, "context": "rollback", "limit": 1})
        check(updated["reached"][0]["head"] == "rollback now takes one hour.", "same-session update lost")

        # Same words, different task. Only the starting key carries the task identity.
        await call(session, "kv_write", {"set": {"task/drill": "Release rehearsal",
                                                 "note/z-second": "rollback now takes three days."}})
        await call(session, "kv_link", {"add": [{"s": "task/drill", "p": "see_also", "o": "note/z-second"}]})
        expected_keys = {"task/start": "note/z-rollback", "task/drill": "note/z-second"}
        for start, key in expected_keys.items():
            scoped, _ = await call(session, "kv_read", {**query, "keys": [start], "context": "rollback", "limit": 1})
            check([r["key"] for r in scoped["reached"]] == [key], "walk crossed into the other task")
        both, _ = await call(session, "kv_search", {"query": "rollback", "mode": "fts", "limit": 2})
        check({r["key"] for r in both} == set(expected_keys.values()), "flat search did not return both options")
        absent, _ = await call(session, "kv_read", {**query, "context": "xylosentinel", "limit": 1})
        no_hits, _ = await call(session, "kv_search", {"query": "xylosentinel", "mode": "fts", "limit": 1})
        check(not no_hits and [r["key"] for r in absent["reached"]] == ["index/notes"],
              "unexpected behavior on an absent term")
        return {"chat_cli_mcp_same_hit": True, "known_notes": len(notes), "links": len(links),
                "all_reached": len(full["reached"]), "all_text_bytes": all_bytes,
                "unranked_cap_text_bytes": first_bytes, "ranked_reads": outcomes,
                "server_instructions_bytes": len((init.instructions or "").encode()),
                "tool_listing_object_bytes": len(listing.model_dump_json(by_alias=True, exclude_none=True).encode()),
                "live_update_verified": True, "scoped_rollback_tasks": len(expected_keys),
                "absent_term_walk_key": absent["reached"][0]["key"],
                "absent_term_walk_score": absent["reached"][0].get("score")}


async def main(binary):
    # A short Unix socket path works on macOS too. Everything the service may ingest lives here.
    with tempfile.TemporaryDirectory(prefix="qh-cl-", dir="/tmp") as directory:
        root = Path(directory)
        env = dict(PATH=os.environ["PATH"], CHATLOG_DIR=str(root / "data"),
                   CHATLOG_SOCKET=str(root / "s"), CHATLOG_CONFIG=str(root / "config.json"),
                   CHATLOG_AUTOSTART="0", CHATLOG_PROJECT="trial", CLAUDE_CONFIG_DIR=str(root / "claude"),
                   XDG_CONFIG_HOME=str(root), XDG_DATA_HOME=str(root), XDG_RUNTIME_DIR=str(root))
        inputs = root / "input"
        inputs.mkdir()
        (root / "config.json").write_text(json.dumps({"sources": [str(inputs)]}), encoding="utf-8")
        transcript = root / "fixture.jsonl"
        events = []
        for role, content in [("user", "What is the amberwindow?"),
                              ("assistant", [{"type": "text", "text": "Allow two hours for rollback."}])]:
            events.append(dict(type=role, uuid=role, cwd=str(root), sessionId="synthetic",
                               timestamp="2026-12-01T10:00:00Z", message={"content": content}))
        transcript.write_text("".join(json.dumps(e) + "\n" for e in events), encoding="utf-8")
        run([binary, "ingest", str(transcript)], root, env)
        with subprocess.Popen([binary, "server", "--source", str(inputs)], env=env, cwd=root,
                              stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL) as server:
            try:
                async with asyncio.timeout(30):
                    while not (root / "s").is_socket():
                        check(server.poll() is None, "Chatlog server exited at startup")
                        await asyncio.sleep(.05)
                    print(json.dumps(await measure(binary, root, env), indent=2))
            finally:
                server.terminate()
                try:
                    server.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    server.kill()
                    server.wait(timeout=5)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("usage: chatlog.py PATH_TO_CHATLOG_BINARY")
    asyncio.run(main(str(Path(sys.argv[1]).resolve(strict=True))))
