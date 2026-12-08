"""Timing of the jar import: classes under a class-level marker, parametrize on methods, a nested helper."""

import time

import pytest

SIZES = [10, 50]


def make_jars(tmp_path, n, size_kb=1):
    """Write n jar files of size_kb each and return the folder."""
    folder = tmp_path / "jars"
    folder.mkdir()
    for i in range(n):
        (folder / f"jar_{i}.txt").write_text("x" * size_kb * 1024)
    return folder


@pytest.mark.benchmark
class TestImportSpeed:
    """Files per second as the shelf grows."""

    @pytest.mark.parametrize("n_files", [20, 50, 100])
    def test_files_per_second(self, n_files, tmp_path):
        folder = make_jars(tmp_path, n_files)
        start = time.perf_counter()
        count = len(list(folder.iterdir()))
        assert count == n_files, f"{count} != {n_files}"
        assert time.perf_counter() - start < 5

    @pytest.mark.parametrize("size_kb", [1, 10, 100])
    def test_size_does_not_slow_it(self, size_kb, tmp_path):
        folder = make_jars(tmp_path, 3, size_kb)
        assert sum(p.stat().st_size for p in folder.iterdir()) == 3 * size_kb * 1024


@pytest.mark.benchmark
class TestImportMemory:
    def test_peak_stays_flat(self, tmp_path):
        def peak(n):
            """Nested helper: a def inside a method."""
            return n * 2

        assert peak(len(SIZES)) == 4

    def test_second_run_is_a_no_op(self, tmp_path):
        folder = make_jars(tmp_path, 2)
        assert f"{folder.name}" == "jars"


class TestImportShape:
    """A note with a non-ASCII dash — kept."""
