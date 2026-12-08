"""Name detection: a fixture with yield, a contextmanager helper, monkeypatch, mock, and names in many scripts."""

import contextlib
import os
from unittest import mock

import pytest

NAMES = {
    "nord": ["Åsa", "Søren", "Björn", "Jürgen", "Zoë"],
    "ja": ["山田太郎", "佐藤花子", "鈴木一郎"],
    "el": ["Αλέξανδρος", "Ελένη"],
    "ru": ["Владимир", "Анастасия"],
    "ar": ["محمد", "فاطمة"],
}


def detect(text, lang):
    return [n for n in NAMES.get(lang, []) if n in text]


@contextlib.contextmanager
def locale_dir(tmp_path, lang):
    """Make a locale folder for lang and yield its path."""
    locale_path = tmp_path / lang
    locale_path.mkdir()
    yield locale_path


@pytest.fixture
def nordic(tmp_path):
    with locale_dir(tmp_path, "nord") as path:
        (path / "names.txt").write_text("\n".join(NAMES["nord"]), encoding="utf-8")
        yield path


def test_nordic_names(nordic):
    text = (nordic / "names.txt").read_text(encoding="utf-8")
    assert detect(text, "nord") == NAMES["nord"]


def test_japanese_names():
    assert detect("今日は山田太郎さんと佐藤花子さん", "ja") == ["山田太郎", "佐藤花子"]


def test_greek_names():
    assert detect("Ο Αλέξανδρος και η Ελένη", "el") == ["Αλέξανδρος", "Ελένη"]


def test_russian_names():
    assert detect("Владимир и Анастасия", "ru") == ["Владимир", "Анастасия"]


def test_arabic_names():
    assert detect("محمد و فاطمة", "ar") == ["محمد", "فاطمة"]


def test_unknown_language():
    assert detect("anything", "xx") == []


def test_env_language(monkeypatch):
    monkeypatch.setenv("NAME_LANG", "nord")
    assert os.environ["NAME_LANG"] == "nord"


def test_mocked_reader():
    with mock.patch("builtins.open", mock.mock_open(read_data="Søren")):
        with open("x") as fh:
            assert detect(fh.read(), "nord") == ["Søren"]


def test_same_name_twice():
    """Same name with a different script tuple yields a different set."""
    assert detect("Björn Björn", "nord") == ["Björn"]


def test_emoji_is_not_a_name():
    assert detect("🙂 Zoë 🙃", "nord") == ["Zoë"]
