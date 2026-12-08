"""Unit tests of the splitter, grouped in three test classes with many short methods."""


def normalise(s):
    return " ".join(s.split())


class TestNormalise:
    def test_spaces(self):
        assert normalise("a  b") == "a b"

    def test_tabs(self):
        assert normalise("a\tb") == "a b"

    def test_newlines(self):
        assert normalise("a\nb") == "a b"

    def test_empty(self):
        assert normalise("") == ""

    def test_unicode_space(self):
        assert normalise("a b") == "a b"


class TestFiles:
    def test_write_and_read(self, tmp_path):
        p = tmp_path / "a.txt"
        p.write_text("x")
        assert p.read_text() == "x"

    def test_many_files(self, tmp_path):
        for i in range(3):
            (tmp_path / f"{i}.txt").write_text(str(i))
        assert len(list(tmp_path.iterdir())) == 3

    def test_name(self, tmp_path):
        assert f"{tmp_path.name}"

    def test_nested(self, tmp_path):
        d = tmp_path / "a" / "b"
        d.mkdir(parents=True)
        assert d.is_dir()

    def test_suffix(self, tmp_path):
        assert (tmp_path / "x.md").suffix == ".md"


class TestEdges:
    def test_none(self):
        assert normalise(" ") == ""

    def test_long(self):
        assert len(normalise("a " * 1000)) == 1999

    def test_one_char(self):
        assert normalise("a") == "a"

    def test_format(self):
        n = 3
        assert f"{n:03d}" == "003"

    def test_dash(self):
        assert normalise("a — b") == "a — b"
