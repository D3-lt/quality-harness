"""Standard output stays clean while a server talks over stdio.

Three tests; each docstring is long, several hold f-string-like braces, and the module docstring spans lines.
"""

import io
import sys


def talk(msg):
    """Write a frame to stdout and anything else to stderr — never mix them."""
    sys.stdout.write(f"{len(msg)}\n{msg}")
    sys.stderr.write(f"log: {msg!r}\n")


def test_stdout_holds_only_frames(capsys):
    """A frame is its length, a newline, then the bytes.

    A log line like "log: {x}" must never reach stdout; the braces here are text, not a format.
    """
    talk("äöü")
    out = capsys.readouterr().out
    assert out == f"{len('äöü')}\näöü"


def test_stderr_gets_the_log(capsys):
    """The log goes to stderr — “journal”."""
    talk("x")
    assert capsys.readouterr().err == f"log: {'x'!r}\n"


def test_redirected_stdout():
    """Swap stdout for a buffer and check the frame byte for byte."""
    buf, old = io.StringIO(), sys.stdout
    sys.stdout = buf
    try:
        talk("🍞")
    finally:
        sys.stdout = old
    assert buf.getvalue() == f"1\n{'🍞'}"
