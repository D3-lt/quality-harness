"""Export to files: two helpers at the top, four tests, with-blocks."""

import csv
import io


def rows():
    return [{"jar": "a", "n": 1}, {"jar": "b", "n": 2}]


def to_csv(items):
    buf = io.StringIO()
    w = csv.DictWriter(buf, fieldnames=["jar", "n"])
    w.writeheader()
    for item in items:
        w.writerow(item)
    return buf.getvalue()


def test_header_first():
    assert to_csv(rows()).splitlines()[0] == "jar,n"


def test_every_row():
    assert len(to_csv(rows()).splitlines()) == 3


def test_round_trip():
    with io.StringIO(to_csv(rows())) as fh:
        back = list(csv.DictReader(fh))
    assert back[1]["jar"] == "b"


def test_empty():
    with io.StringIO(to_csv([])) as fh:
        assert fh.read().strip() == "jar,n"
