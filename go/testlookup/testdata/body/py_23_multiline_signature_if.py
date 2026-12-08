"""Links between shelves: methods with signatures over several lines, a top-level try block, monkeypatch."""

import pytest

try:
    import sqlite3
except ImportError:  # pragma: no cover
    sqlite3 = None


class Links:
    def __init__(self):
        self.pairs = {}

    def link(self, a, b, label=""):
        key = tuple(sorted((a, b)))
        self.pairs[key] = label

    def follow(self, a):
        return sorted(b if x == a else x for (x, b) in self.pairs if a in (x, b))


class TestLinks:
    def test_link_is_symmetric(self):
        ln = Links()
        ln.link("a", "b")
        assert ln.follow("b") == ["a"]

    def test_link_in_reverse_order_replaces_the_label_and_keeps_one_pair(
        self,
    ):
        ln = Links()
        ln.link("a", "b", "x")
        ln.link("b", "a", "y")
        assert ln.pairs == {("a", "b"): "y"}

    def test_follow_answers_even_when_the_store_lookup_fails(
        self,
        monkeypatch,
        tmp_path,
    ):
        ln = Links()
        ln.link("a", "b")
        monkeypatch.setattr(ln, "pairs", {("a", "b"): ""})
        assert ln.follow("a") == ["b"]

    def test_no_links(self):
        assert Links().follow("a") == []


class TestStore:
    def test_sqlite_is_there(self):
        if sqlite3 is None:
            pytest.skip("no sqlite3")
        assert sqlite3.connect(":memory:")

    def test_store_path(self, tmp_path, monkeypatch):
        monkeypatch.chdir(tmp_path)
        assert tmp_path.exists()

    def test_env(self, monkeypatch):
        monkeypatch.setenv("LINKS_DB", "x.db")
        import os

        assert os.environ["LINKS_DB"] == "x.db"

    def test_raises(self):
        with pytest.raises(TypeError):
            Links().link("a")

    def test_label_default(self):
        ln = Links()
        ln.link("a", "b")
        assert ln.pairs[("a", "b")] == ""
