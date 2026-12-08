"""General extraction: many short tests whose literals are almost all non-ASCII."""


def words(s):
    return [w.strip(".,!?;:«»„“”") for w in s.split()]


def test_spanish():
    assert words("Hola, señor!") == ["Hola", "señor"]


def test_low_quotes():
    assert words("„Fußball“ gewann") == ["Fußball", "gewann"]


def test_german():
    assert words("Grüße aus Köln") == ["Grüße", "aus", "Köln"]


def test_french():
    assert words("«Ça va?»") == ["Ça", "va"]


def test_hungarian():
    assert words("Árvíztűrő tükörfúrógép") == ["Árvíztűrő", "tükörfúrógép"]


def test_turkish():
    assert words("Pijamalı hasta yağız şoföre") == ["Pijamalı", "hasta", "yağız", "şoföre"]


def test_greek():
    assert words("Γειά σου κόσμε") == ["Γειά", "σου", "κόσμε"]


def test_russian():
    assert words("Съешь же ещё этих") == ["Съешь", "же", "ещё", "этих"]


def test_japanese():
    assert words("こんにちは 世界") == ["こんにちは", "世界"]


def test_chinese():
    assert words("你好 世界") == ["你好", "世界"]


def test_korean():
    assert words("안녕하세요 세계") == ["안녕하세요", "세계"]


def test_hebrew():
    assert words("שלום עולם") == ["שלום", "עולם"]


def test_arabic():
    assert words("مرحبا بالعالم") == ["مرحبا", "بالعالم"]


def test_hindi():
    assert words("नमस्ते दुनिया") == ["नमस्ते", "दुनिया"]


def test_emoji():
    assert words("🍞 🥖 🥐") == ["🍞", "🥖", "🥐"]


def test_combining_marks():
    assert words("é à") == ["é", "à"]


def test_mixed():
    n = 2
    assert words(f"Brød {n}× — 🍞") == ["Brød", f"{n}×", "—", "🍞"]
