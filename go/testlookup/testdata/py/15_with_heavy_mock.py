"""Hook commands: nearly every test body is nested with-blocks of mock.patch, plus a lambda and pytest.raises."""

import json
import subprocess
from unittest import mock

import pytest


def run_hook(name, payload, cwd):
    """Run a hook and return its parsed output."""
    out = subprocess.run(["hook", name], input=json.dumps(payload), capture_output=True, text=True, cwd=cwd)
    return json.loads(out.stdout or "{}")


def test_start_hook_prints_state(tmp_path):
    with mock.patch("subprocess.run") as run:
        run.return_value = mock.Mock(stdout='{"state": "ok"}')
        assert run_hook("start", {}, tmp_path) == {"state": "ok"}


def test_stop_hook_saves(tmp_path):
    with mock.patch("subprocess.run") as run:
        with mock.patch("json.dumps", return_value="{}") as dumps:
            run.return_value = mock.Mock(stdout="{}")
            run_hook("stop", {"a": 1}, tmp_path)
            dumps.assert_called_once()


def test_hook_with_empty_output(tmp_path):
    with mock.patch("subprocess.run", return_value=mock.Mock(stdout="")):
        assert run_hook("x", {}, tmp_path) == {}


def test_hook_with_bad_json(tmp_path):
    with mock.patch("subprocess.run", return_value=mock.Mock(stdout="{")):
        with pytest.raises(json.JSONDecodeError):
            run_hook("x", {}, tmp_path)


def test_hook_cwd_is_passed(tmp_path):
    with mock.patch("subprocess.run") as run:
        run.return_value = mock.Mock(stdout="{}")
        run_hook("x", {}, tmp_path)
        assert run.call_args.kwargs["cwd"] == tmp_path


def test_hook_payload_is_json(tmp_path):
    seen = {}
    with mock.patch("subprocess.run", side_effect=lambda *a, **k: seen.update(k) or mock.Mock(stdout="{}")):
        run_hook("x", {"k": "v"}, tmp_path)
    assert json.loads(seen["input"]) == {"k": "v"}


def test_hook_name_is_second_arg(tmp_path):
    with mock.patch("subprocess.run") as run:
        run.return_value = mock.Mock(stdout="{}")
        run_hook("named", {}, tmp_path)
        assert run.call_args.args[0] == ["hook", "named"]


def test_three_levels_of_with(tmp_path):
    with mock.patch("subprocess.run") as run:
        with mock.patch("json.loads", return_value={}):
            with open(tmp_path / "log.txt", "w") as log:
                run.return_value = mock.Mock(stdout="ignored")
                log.write(str(run_hook("x", {}, tmp_path)))
    assert (tmp_path / "log.txt").read_text() == "{}"


def test_hook_error_propagates(tmp_path):
    with mock.patch("subprocess.run", side_effect=OSError("no hook")):
        with pytest.raises(OSError):
            run_hook("x", {}, tmp_path)


def test_unicode_payload(tmp_path):
    with mock.patch("subprocess.run") as run:
        run.return_value = mock.Mock(stdout='{"größe": "très bien"}')
        assert run_hook("x", {}, tmp_path)["größe"] == "très bien"
