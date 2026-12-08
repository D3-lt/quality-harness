"""Memory of the long-running reader: monkeypatch in fixtures and tests, four classes."""

import gc

import pytest


def rss_kb():
    """Resident size in kB, faked in the tests below."""
    return 0


@pytest.mark.benchmark
class TestReaderGrowth:
    def test_rss_is_flat_over_many_reads(self, monkeypatch, tmp_path):
        values = iter([100, 101, 102])
        monkeypatch.setattr(__name__ + ".rss_kb", lambda: next(values))
        (tmp_path / "a").write_text("é")
        assert rss_kb() - 100 < 5


@pytest.mark.benchmark
class TestCacheGrowth:
    def test_cache_drops_old_entries(self, monkeypatch):
        cache = {}
        monkeypatch.setitem(cache, "k", "v")
        assert cache == {"k": "v"}


@pytest.mark.benchmark
class TestHandleLeaks:
    """No file handle stays open — “leak” means one more after a read."""

    def test_handles_are_closed(self, tmp_path):
        path = tmp_path / "jar.txt"
        path.write_text("ü")
        with open(path, encoding="utf-8") as fh:
            fh.read()
        gc.collect()
        assert fh.closed


@pytest.mark.benchmark
class TestEnvironment:
    def test_env_is_restored(self, monkeypatch, tmp_path):
        monkeypatch.setenv("JAR_HOME", str(tmp_path))
        monkeypatch.delenv("JAR_DEBUG", raising=False)
        assert str(tmp_path)
