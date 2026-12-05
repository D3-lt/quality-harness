"""Check a promised read-only operation against two independent, untouched controls."""

from typing import NamedTuple


class Observation(NamedTuple):
    verdict: str
    before: object
    observed: object
    repeated: object


def compare_observer(fresh, observe, snapshot):
    """Use fresh equivalent subjects and detached, finite, equality-comparable snapshots.

    Exceptions propagate to the caller. A failed setup or readout supplies no comparison.
    The second control screens for drift; agreement cannot establish determinism.
    """
    before = snapshot(fresh())
    subject = fresh()
    observe(subject)
    observed = snapshot(subject)
    repeated = snapshot(fresh())
    if before != repeated:
        verdict = "unstable"
    elif before != observed:
        verdict = "changed"
    else:
        verdict = "preserved"
    return Observation(verdict, before, observed, repeated)
