"""Splitting a conversation into exchanges.

Long docstrings at module, function and inner level; a docstring holding code that looks like a test.
"""


def split(text):
    return [part for part in text.split("\n\n") if part.strip()]


def test_split_keeps_each_exchange():
    """An exchange is a question and its answer.

    def test_not_real():
        pass

    The block above is text inside a docstring, not a function.
    """
    assert len(split("q1\na1\n\nq2\na2")) == 2


def test_split_drops_noise():
    """Lines that are only whitespace — “noise” — are dropped.

    This is what makes a later cleanup apply to existing transcripts:
    the noise rule runs on every read, not only on new text.
    """
    assert split("\n\n  \n\nq\na") == ["q\na"]


def test_split_handles_non_ascii():
    """Frage und Antwort — non-ASCII text splits the same way."""
    with open(__file__, encoding="utf-8") as fh:
        assert "Frage" in fh.read()
    assert split("où ?\noui\n\npourquoi ?\nparce que") == ["où ?\noui", "pourquoi ?\nparce que"]


def test_split_of_nothing():
    '''Single quotes for the docstring this time.'''
    with open(__file__, encoding="utf-8"):
        pass
    with open(__file__, encoding="utf-8") as a, open(__file__, encoding="utf-8") as b:
        assert a.read() == b.read()
    assert split("") == []
