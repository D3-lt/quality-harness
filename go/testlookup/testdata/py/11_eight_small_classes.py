"""A compact notation for labels: eight small test classes, two or three methods each."""


def encode(s):
    return s.replace(" ", "_").lower()


def decode(s):
    return s.replace("_", " ")


class TestEncodeBasic:
    def test_space(self):
        assert encode("a b") == "a_b"

    def test_case(self):
        assert encode("AB") == "ab"


class TestEncodeEmpty:
    def test_empty(self):
        assert encode("") == ""

    def test_only_space(self):
        assert encode(" ") == "_"


class TestDecodeBasic:
    def test_underscore(self):
        assert decode("a_b") == "a b"

    def test_plain(self):
        assert decode("ab") == "ab"


class TestRoundTrip:
    def test_lower(self):
        assert decode(encode("a b")) == "a b"

    def test_upper_is_lost(self):
        assert decode(encode("A B")) == "a b"

    def test_twice(self):
        assert encode(encode("a b")) == "a_b"


class TestSymbols:
    def test_dash(self):
        assert encode("a-b") == "a-b"

    def test_dot(self):
        assert encode("a.b") == "a.b"


class TestUnicode:
    def test_letters(self):
        assert encode("Ä B") == "ä_b"

    def test_decode(self):
        assert decode("ä_b") == "ä b"


class TestLong:
    def test_long(self):
        assert len(encode("a " * 50)) == 100

    def test_many_underscores(self):
        assert decode("___") == "   "


class TestTypes:
    def test_str(self):
        assert isinstance(encode("a"), str)

    def test_not_bytes(self):
        assert not isinstance(decode("a"), bytes)

    def test_identity(self):
        assert encode("x") == "x"
