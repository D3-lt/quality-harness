"""Hidden lines in a journal file: one class, a def nested inside a method, mock and with-blocks."""

import json
from unittest import mock


def visible(lines):
    return [json.loads(l) for l in lines if not json.loads(l).get("hidden")]


class TestVisibility:
    def test_hidden_lines_are_dropped(self):
        lines = ['{"t": "a"}', '{"t": "b", "hidden": true}']
        assert visible(lines) == [{"t": "a"}]

    def test_reader_is_mocked(self):
        with mock.patch("builtins.open", mock.mock_open(read_data='{"t": "ø"}\n')):
            with open("journal.jsonl") as fh:
                assert visible(fh.read().splitlines()) == [{"t": "ø"}]

    def test_nested_helper(self):
        def line(text, hidden=False):
            """A def nested in a method: not a test of its own."""
            return json.dumps({"t": text, "hidden": hidden})

        assert visible([line("a"), line("b", True)]) == [{"t": "a"}]

    def test_unicode_text(self):
        assert visible(['{"t": "äöü — ✓"}']) == [{"t": "äöü — ✓"}]
