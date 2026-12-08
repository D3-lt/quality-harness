"""Storage backends: a non-test helper class, many top-level tests, pytest.raises in with-blocks, non-ASCII data."""

import json

import pytest


class FakeBackend:
    """In-memory backend — « mémoire », not a test class."""

    def __init__(self):
        self.rows = {}

    def put(self, key, value):
        if not key:
            raise ValueError("empty key")
        self.rows[key] = value

    def get(self, key):
        return self.rows[key]


def test_put_then_get():
    b = FakeBackend()
    b.put("a", "pomme")
    assert b.get("a") == "pomme"


def test_empty_key_is_refused():
    with pytest.raises(ValueError):
        FakeBackend().put("", "x")


def test_missing_key_raises():
    with pytest.raises(KeyError):
        FakeBackend().get("fehlt")


def test_unicode_keys_round_trip():
    b = FakeBackend()
    for k in ["äöüßåæø", "日本語", "Ελληνικά", "🍞"]:
        b.put(k, k[::-1])
    assert b.get("🍞") == "🍞"


def test_json_dump_keeps_non_ascii(tmp_path):
    path = tmp_path / "rows.json"
    path.write_text(json.dumps({"größe": "brød"}, ensure_ascii=False), encoding="utf-8")
    assert "größe" in path.read_text(encoding="utf-8")


def test_overwrite_keeps_last():
    b = FakeBackend()
    b.put("a", 1)
    b.put("a", 2)
    assert b.get("a") == 2


def test_two_backends_do_not_share():
    a, b = FakeBackend(), FakeBackend()
    a.put("k", 1)
    with pytest.raises(KeyError):
        b.get("k")


def test_bad_json_raises(tmp_path):
    path = tmp_path / "bad.json"
    path.write_text("{", encoding="utf-8")
    with pytest.raises(json.JSONDecodeError):
        json.loads(path.read_text(encoding="utf-8"))


def test_rows_are_a_dict():
    assert isinstance(FakeBackend().rows, dict)


def test_long_value(tmp_path):
    b = FakeBackend()
    b.put("long", "ø" * 10000)
    assert len(b.get("long")) == 10000


def test_none_value():
    b = FakeBackend()
    b.put("n", None)
    assert b.get("n") is None


def test_type_error_on_unhashable_key():
    with pytest.raises(TypeError):
        FakeBackend().put(["x"], 1)
