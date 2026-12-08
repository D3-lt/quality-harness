"""Recall at k: f-strings in asserts, messages and docstrings, a marker and parametrize on a class method."""

import pytest

SIZES = [50, 200]


def recall(found, wanted, k):
    hits = len(set(found[:k]) & set(wanted))
    return hits / max(1, len(wanted))


@pytest.mark.benchmark
class TestRecallThreshold:
    """Recall@5 and @10 with all jars in one bucket — the floor is 0.8."""

    @pytest.mark.parametrize("n_jars", SIZES)
    def test_recall_at_five(self, n_jars, tmp_path):
        found = [f"jar-{i}" for i in range(n_jars)]
        wanted = [f"jar-{i}" for i in range(5)]
        r = recall(found, wanted, 5)
        assert r >= 0.8, f"recall@5={r:.2f} for {n_jars} jars"

    @pytest.mark.parametrize("n_jars", SIZES)
    def test_recall_at_ten(self, n_jars, tmp_path):
        found = [f"jar-{i}" for i in range(n_jars)]
        r = recall(found, found[:10], 10)
        note = f"{'≥'} 0.8 → {r}"
        assert r == 1.0, f"{note} ({n_jars=})"
        assert f"{r!r}" == "1.0"
        assert f"{{literal braces}}" == "{literal braces}"
