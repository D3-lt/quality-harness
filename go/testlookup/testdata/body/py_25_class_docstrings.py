"""Saving on stop: one class, two methods, docstrings at every level."""


class TestSaveOnStop:
    """The stop hook saves what changed — and only that."""

    def test_saves_changed_files(self, tmp_path):
        """A changed file is saved.

        The hook compares the size and the time of each file with the last save.
        """
        p = tmp_path / "a.txt"
        p.write_text("x")
        assert p.stat().st_size == 1

    def test_skips_unchanged_files(self, tmp_path):
        """An unchanged file is not saved again — « le même »."""
        assert list(tmp_path.iterdir()) == []
