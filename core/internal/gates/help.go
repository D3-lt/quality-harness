package gates

const versionHelp = "--version prints this gate's name, version and plugin root.\n"

const rubric = "Evidence and Clarity — judge the record against these, and say which fail and why.\n" +
	"Nothing here blocks; a finding is a thing to fix or to justify in the record itself.\n" +
	"\n" +
	"EVIDENCE — does the decision rest on observed facts rather than preference?\n" +
	"  E1  Context cites something observable: a measurement, a date, a file path, a\n" +
	"      command and its output, an incident, a source. Not \"the current approach\n" +
	"      is slow\" but what was slow, by how much, measured how.\n" +
	"  E2  Every alternative names why it was NOT chosen, in its own terms.\n" +
	"  E3  A comparative claim (\"faster\", \"cheaper\", \"safer\") carries a number or a\n" +
	"      named source somewhere in the record.\n" +
	"  E4  A named check can fail FOR THIS ARTIFACT, not merely in general. An\n" +
	"      `Enforced-by:` header or a Reachability rung may name a real, passing,\n" +
	"      correctly written gate whose universe does not contain the thing the record\n" +
	"      is about — a struct-tag check cited for a conditional map entry, say. It\n" +
	"      reads as enforcement and is decoration. Deleting the thing the record\n" +
	"      protects should turn the named check red; if nobody has tried, the claim is\n" +
	"      untested. Nothing can decide this mechanically (BACKLOG \u00a753), which is why\n" +
	"      it is a question here rather than a rule in adr-lint.\n" +
	"\n" +
	"CLARITY — will a reader in a year know what was decided?\n" +
	"  C1  The Decision commits. It says what will be done, not what might be.\n" +
	"  C2  Nothing is left to be filled in later.\n" +
	"  C3  Consequences state at least one cost. A decision with only upside had no\n" +
	"      trade-off, which means the alternatives were not real.\n"
const specUsage = `usage: spec-verify [-h] [--draft | --spec | --implemented] [--repo REPO]
                   [--collect]
                   specs [specs ...]
`

var usage = map[string]string{
	"postmortem-verify": "postmortem-verify — validate a postmortem against the /postmortem schema.\n" +
		"\n" +
		"Usage: postmortem-verify FILE.md [FILE.md ...]\n" +
		"\n" +
		versionHelp,
	"adr-judge": "adr-judge — Evidence and Clarity, the two things a schema cannot see.\n" +
		"\n" +
		"adr-lint answers \"is this record well formed and is its work proved?\". This\n" +
		"answers a different question: does the record rest on anything observable, and\n" +
		"will a future reader know what was decided? Those are the axes adr-kit\n" +
		"(rvdbreemen/adr-kit, MIT) judges with a model. This judges them with rules.\n" +
		"\n" +
		"All findings are advisory. A heuristic about prose cannot establish whether\n" +
		"the work is done. A broken invocation or an unreadable record is an error.\n" +
		"\n" +
		"`--rubric` prints the questions instead of answering them. That is the model\n" +
		"half, deliberately: the agent reading this IS a model, so it can judge the\n" +
		"qualitative residue itself against a fixed rubric, with no API key, no network,\n" +
		"and no verdict laundered into evidence.\n" +
		"\n" +
		"Usage:\n" +
		"  adr-judge <adr.md>\n" +
		"  adr-judge --rubric\n" +
		"\n" +
		versionHelp,
	"arch-lint": "arch-lint — executable gate for per-repo architecture docs (bundled architecture template).\n" +
		"\n" +
		"Usage: arch-lint <architecture.md>\n" +
		"\n" +
		"Checks:\n" +
		"  Header   : **Status:** line · **Gate command:** line with a backticked command\n" +
		"  Sections : Module Map, Dependency Contracts, Concept Ownership (DRY), Composition Root,\n" +
		"             Test Doubles, Trust & Data Boundaries, Superseded — all present;\n" +
		"             all but Module Map may be `None — <reason>`\n" +
		"  Module   : Module Map has ≥1 data row (backticked path)\n" +
		"  Checks   : every rule-table data row's last cell is an executable check —\n" +
		"             backticked command/test path or `(deferred: <pointer>)` ·\n" +
		"             sync-prose (\"keep in sync\", \"manually\", \"by review\", …) rejected ·\n" +
		"             unfilled template placeholders (<…>) rejected\n" +
		"  Symbols  : a backticked symbol in a check cell must EXIST — in the file the same cell\n" +
		"             names, or somewhere in the repo. A row citing a check that is not there is\n" +
		"             the same defect as a missing path, one level in. If the symbol reads as a\n" +
		"             test, a failure call must be reachable in its body: a test that cannot go\n" +
		"             red is evidence of nothing. Rows tagged (deferred: …) are skipped.\n" +
		"  Vacuous  : gates that cannot fail — markdown-escaped \\| inside a command matches\n" +
		"             nothing · path-like tokens in check cells and the Gate command must exist\n" +
		"             in the repo ('! grep PAT missing-path' inverts exit 2 into a permanent\n" +
		"             pass). A check whose path doesn't exist yet is tagged (deferred: <pointer>).\n" +
		"\n" +
		versionHelp,
	"adr-debt": "adr-debt — surface deferred scope + open follow-ups across an ADR corpus.\n" +
		"\n" +
		"Usage: adr-debt <adr-dir> [<adr-dir> ...]\n" +
		"\n" +
		"Scans every *.md under each dir (ADRs and task files) for:\n" +
		"  - Out of Scope bullets tagged `(deferred: <pointer>)`\n" +
		"  - unchecked Follow-ups items (`- [ ]`)\n" +
		"Files named architecture.md are scanned line-by-line instead: any `(deferred: <pointer>)`\n" +
		"counts (rule rows whose check doesn't exist yet). Pass the arch doc's dir too when it lives\n" +
		"outside the ADR dir: `adr-debt docs/adr docs`. A file under a fixture or generated directory\n" +
		"below a dir (such as `fixtures`, `golden` or `node_modules`) is not\n" +
		"scanned: no record of the repository lives there. Name such a corpus itself to scan it. The\n" +
		"skipped files are counted on stderr, the first few named, so a real record there is not dropped unseen.\n" +
		"\n" +
		"Typed `(permanent...)` entries are either chosen boundaries or cited facts;\n" +
		"neither kind is reported. Legacy permanent spellings remain unswept too.\n" +
		"Pointers that look like a file path or an ADR id must resolve (relative to the\n" +
		"file, the scanned dir, or the git root); prose/URL/F-n pointers are listed as-is.\n" +
		"\n" +
		"The loop: run this at /adr-write time. Every reported item is either pulled\n" +
		"into the new ADR's Context, re-deferred with a fresh pointer, or classified as\n" +
		"`(permanent: boundary: <reason>)` / `(permanent: fact: <claim>; citation: <typed receipt>)`.\n" +
		"Debt that is never surfaced is debt that was silently dropped — this report is the\n" +
		"surfacing mechanism.\n" +
		"\n" +
		versionHelp,
	"adr-retire-check": "Verify an opt-in ADR archive catalog and its active discovery/obligation receipts.\n" +
		"\n" +
		"Usage:\n" +
		"  adr-retire-check <archive-readme>\n" +
		"  adr-retire-check --adopt <active-root> <archive-root>\n" +
		"\n" +
		"The archive README supplies **Active corpus:** as a path relative to the archive.\n" +
		"With --adopt, MIGRATION-REQUIRED identifies issues to resolve before adoption.\n" +
		"\n" +
		versionHelp,
	"spec-verify": specUsage + "\n" +
		"spec-verify — executable gate for facts-first specs (bundled spec template).\n" +
		"\n" +
		"Usage: spec-verify [--draft|--spec|--implemented] [--repo PATH] [--collect] SPEC.md [SPEC.md ...]\n" +
		"\n" +
		"Modes (cumulative):\n" +
		"  --draft        structure only: sections, scenario grammar, UC failure coverage,\n" +
		"                 Facts/Grill Log row validity. Open Questions and @draft allowed.\n" +
		"  --spec         (default) + Open Questions empty, no @draft tags anywhere,\n" +
		"                 every bound test exists as a language-level test definition;\n" +
		"                 --collect asks the detected stack's collector instead.\n" +
		"  --implemented  + run every @implemented test; any failure fails the gate.\n" +
		"\n" +
		"Within a spec, findings take priority over UNRUN checks. A partial result\n" +
		"means some checks could not run. Across specs, the highest code wins.\n" +
		"\n" +
		versionHelp +
		"\n" +
		"positional arguments:\n" +
		"  specs\n" +
		"\n" +
		"options:\n" +
		"  -h, --help     show this help message and exit\n" +
		"  --draft\n" +
		"  --spec\n" +
		"  --implemented\n" +
		"  --repo REPO    repo root (default: git toplevel of the spec's directory)\n" +
		"  --collect      prove test existence via the detected stack's collector\n" +
		"                 instead of source definitions\n",
}
