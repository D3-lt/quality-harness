"""Extra config keys: every test writes a file under tmp_path."""

import json


def load(path):
    """Read the config, falling back to {}."""
    try:
        with open(path) as fh:
            return json.load(fh)
    except FileNotFoundError:
        return {}


def test_missing_file_is_empty(tmp_path):
    assert load(tmp_path / "none.json") == {}


def test_extra_key_is_kept(tmp_path):
    p = tmp_path / "c.json"
    p.write_text('{"extra": 1}')
    assert load(p)["extra"] == 1


def test_nested_key(tmp_path):
    p = tmp_path / "c.json"
    p.write_text('{"a": {"b": 2}}')
    assert load(p)["a"]["b"] == 2


def test_list_value(tmp_path):
    p = tmp_path / "c.json"
    p.write_text('{"l": [1, 2]}')
    assert load(p)["l"] == [1, 2]


def test_bool_value(tmp_path):
    p = tmp_path / "c.json"
    p.write_text('{"on": true}')
    assert load(p)["on"] is True


def test_overwrite(tmp_path):
    p = tmp_path / "c.json"
    p.write_text('{"x": 1}')
    p.write_text('{"x": 2}')
    assert load(p)["x"] == 2


def test_two_files(tmp_path):
    (tmp_path / "a.json").write_text('{"a": 1}')
    (tmp_path / "b.json").write_text('{"b": 1}')
    assert load(tmp_path / "a.json") != load(tmp_path / "b.json")


def test_subfolder(tmp_path):
    d = tmp_path / "sub"
    d.mkdir()
    (d / "c.json").write_text("{}")
    assert load(d / "c.json") == {}


def test_empty_object(tmp_path):
    p = tmp_path / "c.json"
    p.write_text("{}")
    assert load(p) == {}


def test_string_value(tmp_path):
    p = tmp_path / "c.json"
    p.write_text('{"s": "\\"quoted\\""}')
    assert load(p)["s"] == '"quoted"'
