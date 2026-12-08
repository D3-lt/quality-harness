"""First-run setup: many short tests, mock.patch around prompts, non-ASCII prompts and answers."""

from unittest import mock

QUESTIONS = ["Votre prénom ?", "Langue (fr/en) ?", "Dossier ?"]


def ask(questions, reader=input):
    return {q: reader(q) for q in questions}


def test_asks_every_question():
    with mock.patch("builtins.input", side_effect=["Hélène", "fr", "~/pain"]):
        answers = ask(QUESTIONS)
    assert list(answers) == QUESTIONS


def test_name_with_diacritics():
    with mock.patch("builtins.input", return_value="Françoise"):
        assert ask(QUESTIONS[:1])["Votre prénom ?"] == "Françoise"


def test_language_answer():
    with mock.patch("builtins.input", return_value="fr"):
        assert ask(QUESTIONS[1:2]) == {"Langue (fr/en) ?": "fr"}


def test_folder_answer(tmp_path):
    with mock.patch("builtins.input", return_value=str(tmp_path / "dossier")):
        assert ask(QUESTIONS[2:])["Dossier ?"].endswith("dossier")


def test_custom_reader():
    assert ask(["?"], reader=lambda q: q * 2) == {"?": "??"}


def test_empty_questions():
    assert ask([]) == {}


def test_japanese_prompt():
    with mock.patch("builtins.input", return_value="はい"):
        assert ask(["続けますか？"]) == {"続けますか？": "はい"}


def test_emoji_answer():
    with mock.patch("builtins.input", return_value="👍"):
        assert ask(["Ça vous va ?"])["Ça vous va ?"] == "👍"


def test_order_kept():
    with mock.patch("builtins.input", side_effect=["1", "2", "3"]):
        assert list(ask(QUESTIONS).values()) == ["1", "2", "3"]


def test_written_to_file(tmp_path):
    p = tmp_path / "réglages.txt"
    with mock.patch("builtins.input", return_value="äöü"):
        p.write_text(ask(["x"])["x"], encoding="utf-8")
    assert p.read_text(encoding="utf-8") == "äöü"


def test_reader_called_per_question():
    reader = mock.Mock(return_value="a")
    ask(QUESTIONS, reader=reader)
    assert reader.call_count == 3


def test_greek_answer():
    with mock.patch("builtins.input", return_value="Ναι"):
        assert ask(["?"])["?"] == "Ναι"
