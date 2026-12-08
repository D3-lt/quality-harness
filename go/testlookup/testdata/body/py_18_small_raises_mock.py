"""Printing the instructions: four small tests with pytest.raises and mock.patch."""

from unittest import mock

import pytest


def instructions(topic):
    """Return the text of a topic or raise KeyError."""
    return {"start": "Run the binary.", "stop": "Press Ctrl-C."}[topic]


def test_start():
    assert instructions("start").startswith("Run")


def test_unknown_topic():
    with pytest.raises(KeyError):
        instructions("übrig")


def test_printed(capsys):
    with mock.patch("builtins.print") as p:
        print(instructions("stop"))
        p.assert_called_once_with("Press Ctrl-C.")


def test_mocked_topic():
    with mock.patch(__name__ + ".instructions", return_value="x"):
        assert instructions("any") == "x"
