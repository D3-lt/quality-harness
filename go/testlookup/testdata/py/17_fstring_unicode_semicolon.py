"""Messages in several languages: f-strings with non-ASCII, nested quotes, and a line ending in a semicolon."""

MESSAGES = {
    "fr": "Bonjour, {name} ! Vous avez {n} messages reçus.",
    "de": "Hallo, {name}! Sie haben {n} Nachrichten.",
    "ja": "こんにちは、{name}さん！{n}件のメッセージがあります。",
}


def render(lang, **kw):
    return MESSAGES[lang].format(**kw)


def test_french():
    name = "Hélène"
    assert render("fr", name=name, n=3) == f"Bonjour, {name} ! Vous avez 3 messages reçus."


def test_german():
    assert render("de", name="Jörg", n=1) == f"Hallo, {'Jörg'}! Sie haben 1 Nachrichten."


def test_japanese():
    n = 5
    assert render("ja", name="花子", n=n) == f"こんにちは、花子さん！{n}件のメッセージがあります。"


def test_nested_quotes():
    d = {"k": "äöü"}
    assert f"{d['k']}" == "äöü"
    assert f'{d["k"]}' == "äöü"


def test_format_spec():
    x = 3.14159
    assert f"{x:.2f}€" == "3.14€"


def test_semicolon():
    a = 1; b = 2;
    assert f"{a + b}" == "3"


def test_braces_escaped():
    assert f"{{ø}}" == "{ø}"


def test_conversion():
    assert f"{'å'!r}" == "'å'"


def test_multiline_fstring():
    name = "Søren"
    text = (
        f"Name: {name}\n"
        f"Länge: {len(name)}"
    )
    assert text.endswith("5")


def test_missing_key():
    try:
        render("fr", name="x")
    except KeyError as e:
        assert f"{e}" == "'n'"
