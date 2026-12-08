"""Layered reads: five classes, markers above classes and methods, with-blocks inside test bodies."""

import contextlib
import io

import pytest

SIZES = [100, 1000]


def build_shelf(tmp_path, n):
    path = tmp_path / f"shelf_{n}.db"
    path.write_text("\n".join(str(i) for i in range(n)))
    return path


@pytest.mark.benchmark
class TestLayerOne:
    @pytest.mark.parametrize("n_jars", SIZES)
    def test_layer_one_reads_in_time(self, n_jars, tmp_path):
        path = build_shelf(tmp_path, n_jars)
        with open(path) as fh:
            lines = fh.read().splitlines()
        assert len(lines) == n_jars, f"read {len(lines)}"


@pytest.mark.benchmark
class TestLayerTwo:
    @pytest.mark.parametrize("n_jars", SIZES)
    def test_layer_two_filters(self, n_jars, tmp_path):
        path = build_shelf(tmp_path, n_jars)
        with open(path) as fh:
            kept = [line for line in fh if line.startswith("1")]
        assert kept


@pytest.mark.benchmark
class TestLayerThree:
    @pytest.mark.parametrize("n_jars", SIZES)
    def test_layer_three_stays_small(self, n_jars, tmp_path):
        buf = io.StringIO()
        with contextlib.redirect_stdout(buf):
            print(build_shelf(tmp_path, n_jars).stat().st_size)
        assert buf.getvalue().strip()


@pytest.mark.benchmark
class TestWakeUp:
    """Cold start — the first read after a restart."""

    def test_wake_up_cost(self, tmp_path):
        """One read; the cost is printed, not asserted."""
        path = build_shelf(tmp_path, 10)
        assert path.exists()

    def test_wake_up_twice(self, tmp_path):
        assert build_shelf(tmp_path, 1).read_text() == "0"


@pytest.mark.benchmark
class TestSearchLayer:
    def test_search_hits(self, tmp_path):
        text = build_shelf(tmp_path, 20).read_text()
        assert f"{'19'}" in text

    def test_search_misses(self, tmp_path):
        assert "x" not in build_shelf(tmp_path, 3).read_text()
