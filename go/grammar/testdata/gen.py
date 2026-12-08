#!/usr/bin/env python3
"""Fixture generator for go/grammar: runs the Python record grammar (plugin/lib/record.py,
plugin/bin/adr-lint header_val) over every .md under docs/adr and over hostile cases, and writes
the answers to core.json. Usage: python3 -I gen.py  (from anywhere; paths are derived).
Real files are named by path; their exact bytes are frozen into corpus.tar.gz (the Go test reads that, never the live repo);
hostile texts are inline."""
import gzip, hashlib, io, json, os, re, sys, tarfile
from importlib.machinery import SourceFileLoader

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", "..", ".."))
sys.path.insert(0, os.path.join(ROOT, "plugin", "lib"))
import record  # noqa: E402

lint = SourceFileLoader("adr_lint", os.path.join(ROOT, "plugin", "bin", "adr-lint")).load_module()


def sha(lines):
    return hashlib.sha256("\x00".join(lines).encode("utf-8", "surrogatepass")).hexdigest()


def span(s):
    return None if s is None else list(s)


def suite(text, full):
    secs = record._sections(text)
    out = {}
    out["sections"] = [[h, len(ls), sha(ls), st, b, e] for h, ls, st, b, e in secs]
    if full:
        out["section_lines"] = [list(ls) for _h, ls, _s, _b, _e in secs]
    out["sections_of"] = [[k, len(v), sha(v)] for k, v in record.sections_of(text).items()]
    hl = record.header_lines(text)
    out["header_lines"] = [len(hl), sha(hl)]
    out["repeated"] = record.repeated_headings(text)
    uf = record.unterminated_fence(text)
    out["unterminated"] = None if uf is None else list(uf)
    out["spans"] = {h: span(record.section_span(text, h)) for h in {s[0] for s in secs} | {"nope"}}
    fb = record.frontmatter_block(text)
    out["frontmatter"] = None if fb is None else list(fb)
    lines = [ln for ln, _s, _e in record.split_lines(text)]
    uf2 = record.unfenced_lines(lines)
    out["unfenced"] = [len(uf2), sha(uf2)]
    un = record.unfenced_numbered(lines, document=True)
    out["unfenced_doc"] = [len(un), sha([str(i) + ":" + ln for i, ln in un])]
    names = {"Status", "Depends-on", "Covers", "Date", "Nope"}
    names |= set(re.findall(r"^\*\*([^*:\n]{1,30}):\*\*", text, re.M))
    out["header_val"] = {n: lint.header_val(text, n) for n in sorted(names)}
    acc = {}
    for h, ls, _s, _b, _e in secs:
        if "cceptance" in h:
            f = record.acceptance_fence(list(ls))
            f2 = record.acceptance_fence("\n".join(ls))
            n = None if f is None else record.normalize_acceptance(f)
            acc[h] = [f, f2, record.first_fence_line(list(ls)), n,
                      None if n is None else record.acceptance_digest(n)]
    out["acceptance"] = acc
    fs = {}
    for ln in lines[:200]:
        if "`" in ln or "~" in ln:
            fs[ln] = [record.fence_safe(ln), record._fence_opened(ln) and list(record._fence_opened(ln))]
    flat = []
    for ln, (safe, op) in fs.items():
        flat.append(ln + "\x01" + safe + "\x01" + (op[0] + str(op[1]) if op else "-"))
    out["fence_lines"] = [len(flat), sha(flat)]
    return out


HOSTILE = {
    "fence_in_fence": "# T\n\n## A\n````\n```bash\n## not heading\n```\n## still text\n````\n## B\nx\n",
    "tilde_not_closing_backtick": "## A\n```\n~~~\n## in\n```\n## B\n",
    "backtick_info_with_backtick": "## A\n```a`b\n## real heading\n",
    "crlf": "# T\r\n\r\n## A\r\n```bash\r\necho hi\r\n```\r\n## B\r\nx\r\n",
    "cr_only": "# T\r## A\rbody\r## B\r",
    "mixed_breaks": "## A\r\nx\n\ry\r\n## B",
    "repeated": "## A\n1\n## B\n2\n## A\n3\n## B\n4\n## A\n5\n",
    "repeated_order": "## B\n## A\n## A\n## B\n## C\n## C\n",
    "unterminated": "## A\nx\n```bash\necho\n## B\n",
    "unterminated_tilde": "## A\n  ~~~~\nx\n",
    "closer_with_info": "## A\n```\n``` x\n## in\n```\n## B\n",
    "closer_trailing_nel": "## A\n```\n```\u0085\n## in\n",
    "closer_trailing_ws": "## A\n```\n```  \t\n## B\n",
    "frontmatter_fence": "---\nstatus: '```'\n---\n## A\nx\n",
    "frontmatter_bom": "﻿---\na: 1\n...\n## A\n",
    "frontmatter_unclosed": "---\na: 1\n## A\n",
    "frontmatter_fence_after": "---\n```\n---\n## A\n```\n## B\n",
    "heading_no_space": "##A\n## \n##  \n## x  \n## x \n## x　　\n",
    "heading_trailing_vt": "## x\x0b\n## y\x1c\n",
    "heading_unicode_ls": "## a ## b\n## c\u0085\n",
    "heading_indented": " ## A\n## B\n",
    "header_vals": "# T\n**Status:** open\n**Depends-on:**\n\nT1\n**Date:**   \n**Covers:**   x \n**Status:** later\n**A.B:** v\n",
    "header_val_cr": "**Status:** open\r\n**Depends-on:** x\r",
    "header_val_unicode_ws": "**Status:**  ok　\n**Covers:**\x1cz\x1c\n",
    "header_lines_fence": "# T\n```\n## X\n**Status:** fake\n```\n**Status:** real\n## A\n**Status:** later\n",
    "header_lines_no_sections": "# T\n```\nx\n**Status:** x\n",
    "acc_basic": "## Acceptance\n\n```bash\n\n  echo a\n\n  echo b\n\n```\n",
    "acc_sh": "## Acceptance\n```sh\nx\n```\n```bash\ny\n```\n",
    "acc_shell_ws": "## Acceptance\n```shell \t\nx\n```\n",
    "acc_text_first": "## Acceptance\n```text\n```bash\nno\n```\n```bash\nyes\n```\n",
    "acc_BASH": "## Acceptance\n```BASH\nx\n```\n",
    "acc_title": "## Acceptance\n```bash title=x\nx\n```\n",
    "acc_tilde": "## Acceptance\n~~~bash\nx\n~~~\n",
    "acc_unclosed": "## Acceptance\n```bash\nx\n",
    "acc_four": "## Acceptance\n````bash\n```\ninner\n```\n````\n",
    "acc_cr_in_body": "## Acceptance\n```bash\na\rb\n```\n",
    "acc_prose": "## Acceptance\nprose ```bash\n```bash\nx\n```\n",
    "acc_indented": "## Acceptance\n  ```bash\n  x\n  ```\n",
    "acc_trailing_nl_fence_line": "## Acceptance\n```bash\nx\n```\n",
    "nonascii_offsets": "é中## x\n## é中\nbody \U0001f600\n## B\n",
}

SECTION_TEXTS = [
    "```bash\nx\n```", "```bash\n\n  a\n\n```", "~~~bash\nx", "```\n```bash\nx", "x\n```bash\ny\n```\n```bash\nz\n```",
    "", "```bash\n```", "  ```sh\nx\n  ```", "```bash\r\na\r\n```", "```bash\nx\n```\n",
]
NORMALIZE = ["", "\n\n", "a\r\nb\rc", "\n\n  x\n\ny \n\n", "\x0b\nx\x0b", " \nx\n ", "\x1c\nx\n\x1d", "x\u0085y\n", " \t\n", "a\n\n\nb"]
FENCE_LINES = ["```", "````bash", "  ~~~", "\t```x", "```a`b", "~~~a`b", "``", "x```", "```\n", "```\nx", "```\r", "  ```  ", "````\n", "~~```", "  ```", "```\u0085", ""]
FM_VALUES = ["x", " x ", '"x"', "'x'", '"x" # c', "'x'  # c", '"x" y', 'a # c', 'a #c', '"a"b"', "{x}", " 　x ", "﻿x", "\x1cx\x1c", '"a # b"', '"" # c', "'a\"b'", "a\t# c # d", "x#y"]

cases = []
real_files = []
for dp, _dn, fns in sorted(os.walk(os.path.join(ROOT, "docs", "adr"))):
    for fn in sorted(fns):
        if not fn.endswith(".md"):
            continue
        p = os.path.join(dp, fn)
        with open(p, "rb") as f:
            raw = f.read()
        try:
            text = raw.decode("utf-8")
        except UnicodeDecodeError:
            continue
        rel = os.path.relpath(p, ROOT)
        real_files.append((rel, raw))
        cases.append({"path": rel, "want": suite(text, False)})
nreal = len(cases)
for name, text in HOSTILE.items():
    cases.append({"name": name, "text": text, "want": suite(text, True)})

probes = []
for ln in FENCE_LINES:
    o = record._fence_opened(ln)
    row = {"line": ln, "opened": o and list(o), "safe": record.fence_safe(ln),
           "first_fence": record.first_fence_line([ln]),
           "closes": {}}
    for m in ("`", "~"):
        for n in (3, 4):
            row["closes"][m + str(n)] = bool(record._fence_closes(ln, (m, n)))
    probes.append(row)

doc = {
    "real": nreal,
    "cases": cases,
    "probes": probes,
    "normalize": [{"raw": r, "want": record.normalize_acceptance(r), "digest": record.acceptance_digest(record.normalize_acceptance(r))} for r in NORMALIZE],
    "section_texts": [{"text": t, "lines": record.acceptance_fence(t)} for t in SECTION_TEXTS],
    "fm_values": [{"value": v, "want": record._frontmatter_value(v)} for v in FM_VALUES],
}
with gzip.GzipFile(os.path.join(HERE, "corpus.tar.gz"), "wb", mtime=0) as gz:
    with tarfile.open(fileobj=gz, mode="w", format=tarfile.PAX_FORMAT) as tf:
        for rel, raw in sorted(real_files):
            ti = tarfile.TarInfo(rel)
            ti.size, ti.mtime, ti.mode = len(raw), 0, 0o644
            tf.addfile(ti, io.BytesIO(raw))
with open(os.path.join(HERE, "core.json"), "w", encoding="utf-8") as f:
    json.dump(doc, f, ensure_ascii=True, sort_keys=True, separators=(",", ":"))
print("real", nreal, "hostile", len(HOSTILE), "probes", len(probes))
