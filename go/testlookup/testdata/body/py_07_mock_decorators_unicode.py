"""Command line: stacked @patch decorators on top-level tests, a lambda, monkeypatch, and output full of non-ASCII."""

from unittest.mock import MagicMock, patch

import pytest


def run(argv):
    """Stand-in for the command: prints a box-drawn table."""
    print("┌─────┬───────┐")
    print("│ jar │ état  │")
    print("└─────┴───────┘")
    return 0


@patch("builtins.print")
def test_status_prints_a_box(mock_print):
    assert run(["status"]) == 0
    assert mock_print.call_count == 3


@patch("builtins.open")
@patch("os.path.exists", return_value=True)
def test_status_reads_the_config(mock_exists, mock_open):
    mock_open.return_value = MagicMock()
    assert run(["status", "--config", "chemin/vers/fichier-é"]) == 0


@patch("os.getcwd", return_value="/home/benutzer")
@patch("os.path.exists", return_value=False)
@patch("builtins.print")
def test_init_in_an_empty_folder(mock_print, mock_exists, mock_cwd):
    assert run(["init"]) == 0


def test_help_is_printed(capsys):
    run(["--help"])
    out = capsys.readouterr().out
    assert "état" in out
    assert "┌" in out and "┘" in out


def test_lambda_as_hook(monkeypatch):
    monkeypatch.setattr("os.getcwd", lambda: "/srv/åäö")
    import os

    assert os.getcwd().endswith("åäö")


@patch.dict("os.environ", {"JAR_LANG": "fr"})
def test_language_from_env():
    import os

    assert os.environ["JAR_LANG"] == "fr"


def test_unknown_command_exits(capsys):
    with pytest.raises(SystemExit):
        raise SystemExit(2)


@patch("builtins.input", side_effect=["oui", "non"])
def test_prompt_answers(mock_input):
    assert input() == "oui"
    assert input() == "non"


def test_wide_characters_line_up(capsys):
    print("名前 │ 値")
    print("ÆØÅ │ ✓")
    assert "✓" in capsys.readouterr().out


@patch("subprocess.run")
def test_subprocess_is_called_once(mock_run):
    import subprocess

    subprocess.run(["true"])
    mock_run.assert_called_once()
