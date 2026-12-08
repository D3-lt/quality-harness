#!/usr/bin/env python3
"""Generates decode.json: what Python's bytes.decode("utf-8", errors="replace") gives for byte strings.

Run: python3 gen.py   (writes decode.json beside it). corpus.DecodeReplace must give the same text,
because Python's read_text(errors="replace") is how adr-lint reads every record, task and README.
"""
import json
import random
from pathlib import Path

HERE = Path(__file__).resolve().parent
second = [0x7f, 0x80, 0x8f, 0x90, 0x9f, 0xa0, 0xbf, 0xc2]
cases = set()
for lead in range(0x80, 0x100):
    cases.add(bytes([lead]))
    for b in second:
        cases.add(bytes([lead, b]))
        for c in (0x80, 0x41):
            cases.add(bytes([lead, b, c]))
            cases.add(bytes([lead, b, c, 0x80]))
rng = random.Random(1207)
alphabet = [0x41, 0x0a, 0xc3, 0xa9, 0xe2, 0x82, 0xac, 0xf0, 0x9f, 0x98, 0x80, 0xff, 0xed, 0xa0, 0xf4, 0x90, 0xe0, 0x80]
for _ in range(300):
    cases.add(bytes(rng.choice(alphabet) for _ in range(rng.randint(1, 9))))
for text in ["plain", "ünï ✓ 𝔘", "﻿bom", ""]:
    cases.add(text.encode("utf-8"))
ordered = sorted(cases)
json.dump([{"hex": b.hex(), "text": b.decode("utf-8", errors="replace")} for b in ordered],
          open(HERE / "decode.json", "w", encoding="utf-8"))
print("decode.json:", len(ordered), "cases")
