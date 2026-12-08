import pytest


def test_a():
    """doc with `backticks` and assert"""
    assert 1 == 1  # trailing


async def test_b(
    x=")",
):
    with pytest.raises(ValueError):
        raise ValueError()


class T:
    def test_m(self):
        self.assertEqual(1, 1)

    def helper(self):
        pass


def test_empty():
    pass
