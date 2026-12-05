"""Replay the frozen pilot with a local more-itertools Git clone (standard library only)."""
import argparse
import ast
import json
import runpy
import subprocess
import sys
import tempfile
import textwrap
from pathlib import Path
from unittest import TestCase

HERE = Path(__file__).resolve().parent
MODULES = ("__init__.py", "more.py", "recipes.py")


def git_text(repo, revision, path):
    return subprocess.run(
        ["git", "-C", str(repo), "show", f"{revision}:{path}"],
        check=True, capture_output=True, encoding="utf-8", timeout=15,
    ).stdout


def upstream_witness(repo, case):
    source = git_text(repo, case["revisions"][1], "tests/test_more.py")
    cls, method = case["upstream_test"].split(".")
    block = next(n for n in ast.parse(source).body if getattr(n, "name", "") == cls)
    node = next(n for n in block.body if getattr(n, "name", "") == method)
    return textwrap.dedent("\n".join(source.splitlines()[node.lineno - 1:node.end_lineno]))


def observer_trial(api, mi):
    helper = HERE.parents[2] / "plugin" / "skills" / "mutation-audit" / "observer_check.py"
    compare = runpy.run_path(str(helper))["compare_observer"]
    if api == "seekable":
        return {str(size): compare(lambda: mi.seekable([10, 20, 30], maxlen=size),
                                   lambda it: it.peek(), tuple)._asdict() for size in (0, 2)}
    return {str(key): compare(lambda: mi.bucket([10, 20, 11], key=lambda n: n // 10),
                              lambda buckets: key in buckets,
                              lambda buckets: tuple(sorted(buckets)))._asdict() for key in (1, 3)}


def worker(snapshot):
    sys.path.insert(0, str(snapshot))
    import more_itertools as mi

    data = json.load(sys.stdin)
    if data["name"] == "observer":
        return {"result": "observed", "trials": observer_trial(data["source"], mi)}
    scope = {"mi": mi}
    tree = ast.parse(data["source"], filename="<pilot-check>")
    assertions = {n.lineno for n in ast.walk(tree) if isinstance(n, ast.Assert)}
    exec(compile(tree, "<pilot-check>", "exec"), scope)
    try:
        if data["name"] == "check":
            scope["check"](mi)
        else:
            scope[data["name"]](TestCase())
    except Exception as exc:
        trace = exc.__traceback__
        while trace.tb_next is not None:
            trace = trace.tb_next
        assertion = (isinstance(exc, AssertionError) and
                     trace.tb_frame.f_code.co_filename == "<pilot-check>" and
                     trace.tb_lineno in assertions)
        return {"result": "assert" if assertion else "error",
                "exception": type(exc).__name__, "line": trace.tb_lineno}
    return {"result": "pass"}


def replay(repo, data):
    rows = []
    for case in data["cases"]:
        api = case["api"]
        method = case["upstream_test"].split(".")[1]
        checks = [("upstream", method, upstream_witness(repo, case))]
        for arm, suites in data["arms"].items():
            checks.extend((f"{arm}{i}", "check", check["source"])
                          for i, check in enumerate(suites[api], start=1))
        if api in ("seekable", "bucket"):
            checks.append(("posthoc", "observer", api))
        for side, sha in zip(("bug", "fixed", "control_before", "control_after"), case["revisions"], strict=True):
            with tempfile.TemporaryDirectory() as temp:
                package = Path(temp, "more_itertools")
                package.mkdir()
                for name in MODULES:
                    (package / name).write_text(git_text(repo, sha, "more_itertools/" + name), encoding="utf-8")
                for label, func, source in checks:
                    args = [sys.executable, "-IB", str(Path(__file__).resolve()), "--worker", temp]
                    try:
                        run = subprocess.run(args, input=json.dumps({"name": func, "source": source}),
                                             capture_output=True, encoding="utf-8", timeout=5)
                        obs = json.loads(run.stdout) if run.returncode == 0 else {"result": "unrun", "error": run.stderr[-250:]}
                    except subprocess.TimeoutExpired:
                        obs = {"result": "unrun", "error": "timeout"}
                    rows.append({"api": api, "side": side, "check": label, **obs})
    return rows


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    args = parser.add_mutually_exclusive_group(required=True)
    args.add_argument("--repo", type=Path)
    args.add_argument("--worker", type=Path, help=argparse.SUPPRESS)
    options = parser.parse_args()
    if options.worker:
        print(json.dumps(worker(options.worker)))
    else:
        samples = json.loads((HERE / "samples.json").read_text(encoding="utf-8"))
        print(json.dumps(replay(options.repo, samples), indent=2))
