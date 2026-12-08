#!/bin/bash
# Plugin-local PostToolUse dispatcher: immediately report a matching facts-first gate failure.
# The completion hook reruns this same dispatcher and reports again; it refuses nothing.
# Gates: spec-verify --draft (spec files), adr-lint (active ADR + task files),
# adr-retire-check (opt-in archive catalogs), arch-lint (architecture files),
# postmortem-verify.
set -u

f=${1-}
[ -z "$f" ] && exit 0
# The hook event this run was dispatched from, empty when the completion and
# commit boundaries rerun the dispatcher themselves. Only an explicit PostToolUse
# relaxes anything below, so an unknown boundary gets the full finding on stderr.
boundary=${2-}

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname "${BASH_SOURCE[0]}")" && pwd)
BIN=$(dirname "$SCRIPT_DIR")/bin
base=$(basename "$f")
base_lc=$(printf '%s' "$base" | tr '[:upper:]' '[:lower:]')
gate="" out="" rc=0

# PostToolUse additionalContext is stdout (run-shell-hook wraps it).
# Commit/completion — the path runArtifactGates consumes — reads stderr,
# the same stream as the finding text at the bottom of this file. An
# UNPROVEN that stays on stdout there is dropped: measured 2026-09-12,
# runArtifactGates returned null for a plugin copied without lib/, the
# same as all-passed (ADR-005 / ADR-046 T4).
say_unproven() {
  if [ "$boundary" = "PostToolUse" ]; then
    printf '%s\n' "$1"
  else
    printf '%s\n' "$1" >&2
  fi
}

# runArtifactGates supplies a private, disposable ledger for one sequential pass.
# Keep ownership resolution here and key the full argv, not an ADR basename.
# The caller retains the first finding; a repeated command need not report it again.
run_adr_lint() {
  local ledger="" key status lint line said_line
  # QH_ADR_LINT_DEFER=1: the session lints its records once at the end (a gate or adr-verify runs adr-lint itself), not at every
  # edit or commit boundary: a record that locks many files was linted whole after each one, 8-30 s each (measured on a
  # multi-host runner). Off unless set; nothing else of the dispatcher changes.
  if [ "${QH_ADR_LINT_DEFER:-0}" = 1 ]; then return 0; fi
  [ "$boundary" = "PostToolUse" ] || ledger=${QUALITY_HARNESS_ADR_LEDGER-}
  printf -v key '%q ' "$BIN/adr-lint" "$@"
  if [ -n "$ledger" ] && grep -Fqx -- "$key" "$ledger" 2>/dev/null; then
    return 0
  fi
  # A full check already reported the owner's lock findings. Hand off that owner's
  # key so identically named task files from different records stay distinct.
  if [ -n "${QH_LOCK_DRIFT_PASS-}" ]; then
    grep -Fqx -- "$key" "$QH_LOCK_DRIFT_PASS" 2>/dev/null && return 0
    { printf '%s\n' "$key" > "$QH_LOCK_DRIFT_PASS.key"; } 2>/dev/null || :
  fi
  if [ "$boundary" = LockDrift ]; then
    # A full owner check covers every file. A narrow check covers only this pair.
    local scoped_key
    printf -v scoped_key '%q ' "$BIN/adr-lint" --lock-drift "$@" "$QH_LOCK_DRIFT_FILE"
    ledger=${QH_LOCK_DRIFT_PASS-}
    if [ -n "$ledger" ] && grep -Fqx -- "$scoped_key" "$ledger" 2>/dev/null; then
      return 0
    fi
    "$BIN/adr-lint" --lock-drift "$@" "$QH_LOCK_DRIFT_FILE"; status=$?
    if [ -n "$ledger" ] && [ "$status" -le 1 ]; then
      { printf '%s\n' "$scoped_key" >> "$ledger"; } 2>/dev/null || :
    fi
    return "$status"
  fi
  if [ -n "$ledger" ] && [ -s "$ledger.drift" ]; then
    # And a lock line this pass already said as lock drift FOR THIS RECORD is not said again by its own lint.
    lint=$("$BIN/adr-lint" "$@" 2>&1); status=$?
    # A CR is dropped before the comparison: adr-lint's own output ends its lines CRLF on Windows, while the lines the scan
    # kept passed through grep, which drops it (BACKLOG §396, measured on a Windows peer 2026-10-22: equal keys, two lines).
    while IFS= read -r line; do
      said_line=${line%$'\r'}
      grep -Fqx -- "$key"$'\t'"${said_line#"${said_line%%[![:space:]]*}"}" "$ledger.drift" 2>/dev/null || printf '%s\n' "$line"
    done <<< "$lint"
  else
    "$BIN/adr-lint" "$@"; status=$?
  fi
  # A could-not-run or undecided owner verdict cannot cover a later file scan.
  if [ -n "$ledger" ] && [ "$status" -le 1 ]; then
    { printf '%s\n' "$key" >> "$ledger"; } 2>/dev/null || :
  fi
  return "$status"
}

# A template ships placeholders on purpose, so gating one as a project artifact
# fails by design — and that failure blocked the edit, then every later commit in
# the session, in every repository, because the path stayed in mutationPaths.
# Measured 2026-08-25 against a user-global adr-template.md. Selection is
# the bug: the gates are right to reject a placeholder ADR when asked directly,
# which is what the "placeholder and invalid artifacts are rejected" test pins.
case "$base_lc" in
  *-template.md) exit 0 ;;
esac
case "$(dirname "$f")" in
  */templates|*/templates/) exit 0 ;;
esac

# ⚠ A DOCUMENT *ABOUT* POSTMORTEMS IS NOT A POSTMORTEM, and the section headings alone
# cannot tell them apart — the skill that TEACHES this format lists every heading it
# requires, so `plugin/skills/postmortem/SKILL.md` matched and was linted as a malformed
# postmortem on every edit to it. Advice that is always wrong on a whole class of file
# is advice a reader learns to skim (ADR-037), and this one fired inside the plugin that
# ships it. Reported by the dispatcher itself, 2026-09-07.
#
# The discriminator is the FRONTMATTER, which is what `postmortem-verify` actually reads
# and what a document about the format has no reason to carry: a real postmortem
# declares `date`, `category` or `severity`; a guide, a template or a skill declares
# `name`/`description` or nothing. A path under `docs/postmortems/` still routes here
# whatever its frontmatter, because there the author has said what the file is.
# ⚠ A UTF-8 BOM DEFEATS A `^#` ANCHOR ON LINUX AND NOT ON macOS, so the platform
# that develops this cannot see it (CLAUDE.md §7). Measured 2026-09-09 on the
# same file, `EF BB BF # ADR-001: Legacy`:
#
#   GNU grep 3.11 (debian)   ^# ADR-[0-9]  ->  0 matches   (control, no BOM: 1)
#   busybox grep 1.37        ^# ADR-[0-9]  ->  0 matches
#   BSD grep (macOS 15)      ^# ADR-[0-9]  ->  1 match     — skips the BOM itself
#
# So a BOM-led legacy record routed nowhere on Linux and Windows and the boundary
# exited silently — §190's fail-open, preserved by three bytes. Reported by a
# different-lineage review whose own evidence line said BOTH greps miss it; that
# did not reproduce here, because it was read on macOS. The finding was right and
# its measurement was platform-silent.
#
# Stripped rather than anchored around: the title patterns below scan the WHOLE
# file on purpose, and narrowing them to line 1 would trade this silence for
# another one.
#
# ⚠ BYTE-ORIENTED, BECAUSE THE FIRST VERSION OF THIS HELPER ERASED A FILE. It
# read the first line into a variable, and `read` returns non-zero at EOF even
# when it filled that variable — so a one-line record with NO TRAILING NEWLINE
# produced nothing at all. `grep '^# ADR-'` matched such a file BEFORE the helper
# existed and missed it after: a fail-open introduced by the fix for a fail-open,
# caught by review before it shipped (BACKLOG §193). Reading bytes also keeps
# NULs and does not buffer an arbitrarily long first line.
bom_free() {
  if [ "$(head -c 3 -- "$1" 2>/dev/null | od -An -tx1 | tr -d ' \n')" = "efbbbf" ]; then
    tail -c +4 -- "$1"
  else
    cat -- "$1"
  fi
}

# The file as its structure reads: BOM-free, CR-free, and every fenced code block
# blanked line for line, so an example in a document is not the document's own
# title or sections (BACKLOG §297). A tutorial's example task, inside a ```` fence,
# routed the tutorial as a task and told it its owning ADR was missing. The fence
# grammar is `record.py`'s: an opener of three or more backticks or tildes after
# any indent (a backtick opener whose info string holds a backtick is not one),
# closed by the same character at least as long with only blanks after it. An
# unclosed fence runs to the end, as it does there. An HTML comment block and a
# `<pre>` block are blanked too: a task title inside either still routed the doc as a
# task (a Windows chaos round on 2.111.0-rc, §297's siblings).
# The opener's regex repeats its character by hand, never with an interval such as {3,}: mawk, the awk of Debian and
# Ubuntu, has none, and there no fence was ever seen.
# `unfenced FILE fences` blanks code fences only, as record.py's section walker reads them; plain `unfenced FILE` also
# blanks HTML comments and <pre> blocks, for the routing above that must not read an example as the file's own title.
unfenced() {
  bom_free "$1" | awk -v fences_only="${2:+1}" '
    {
      line = $0
      sub(/\r$/, "", line)
      lead = ""; rest = ""
      if (match(line, /^[ \t]*(````*|~~~~*)/)) {
        lead = substr(line, 1, RSTART + RLENGTH - 1); sub(/^[ \t]*/, "", lead)
        rest = substr(line, RSTART + RLENGTH)
      }
      if (fence == "") {
        if (!fences_only) {
          if (comment) { if (index(line, "-->")) comment = 0; print ""; next }
          if (pre) { if (tolower(line) ~ /<\/pre[ \t]*>/) pre = 0; print ""; next }
          if (line ~ /^[ \t]*<!--/) { if (!index(line, "-->")) comment = 1; print ""; next }
          if (tolower(line) ~ /^[ \t]*<pre([ \t>]|$)/) { if (tolower(line) !~ /<\/pre[ \t]*>/) pre = 1; print ""; next }
        }
        if (lead != "" && !(substr(lead, 1, 1) == "`" && index(rest, "`"))) { fence = lead; print ""; next }
        print line
        next
      }
      if (lead != "" && substr(lead, 1, 1) == substr(fence, 1, 1) && length(lead) >= length(fence) && rest ~ /^[ \t]*$/) fence = ""
      print ""
    }'
}

is_postmortem() {
  local text
  text=$(unfenced "$1")
  grep -q '^## Symptom' <<< "$text" && grep -q '^## Root Cause' <<< "$text" \
    && grep -q '^## Investigation' <<< "$text" && grep -q '^## Lesson' <<< "$text" \
    && awk 'NR==1 && $0!="---" {exit 1} NR>1 && $0=="---" {exit 1}
            /^(date|category|severity):[ \t]/ {found=1; exit 0}
            END {exit found?0:1}' "$1"
}

is_archive_catalog() {
  grep -q '^\*\*Lifecycle:\*\* Frozen historical ADR records$' "$1"
}

archive_catalog_for() {
  local dir readme
  dir=$(CDPATH= cd -- "$(dirname "$1")" 2>/dev/null && pwd -P) || return 1
  while [ "$dir" != "/" ]; do
    readme="$dir/README.md"
    if [ -f "$readme" ] && is_archive_catalog "$readme"; then
      printf '%s\n' "$readme"
      return 0
    fi
    dir=$(dirname "$dir")
  done
  return 1
}

# Sets in_repo and in_repo_rel to the repository holding $1 and $1's path inside it, through the nearest directory
# that still exists (the path itself may be deleted). Fails when no repository holds it.
repo_path_of() {
  local target="$1" dir leaf suffix=""
  case "$target" in
    /*|[A-Za-z]:/*) ;;
    *) target="$PWD/$target" ;;
  esac
  leaf=$(basename "$target")
  dir=$(dirname "$target")
  while [ ! -d "$dir" ] && [ "$dir" != "/" ]; do
    suffix="/$(basename "$dir")$suffix"
    dir=$(dirname "$dir")
  done
  dir=$(cd "$dir" 2>/dev/null && pwd -P) || return 1
  target="$dir$suffix/$leaf"
  in_repo=$(git -C "$dir" rev-parse --show-toplevel 2>/dev/null) || return 1
  in_repo=$(cd "$in_repo" 2>/dev/null && pwd -P) || return 1
  case "$target" in "$in_repo"/*) ;; *) return 1 ;; esac
  in_repo_rel="${target#"$in_repo"/}"
}

# The history bases, one per line, by `historyBases` in run-shell-hook.mjs: split on commas and whitespace, a name
# outside that rule dropped, HEAD when none is left. The batch answers from the same list (Codex review, 2026-10-12:
# `HEAD,<sha>` was two bases there and one unreadable base here, so the two said different things about one path).
history_bases() {
  local raw="${QUALITY_HARNESS_HISTORY_BASES-}" base found="" list=()
  # read -a, not an unquoted expansion: a `*` in the variable must not glob into file names.
  IFS=$' \t\n\r\v\f,' read -r -d '' -a list <<< "$raw" || true
  for base in ${list[@]+"${list[@]}"}; do
    [[ "$base" =~ ^[A-Za-z0-9._/^~-]{1,200}$ ]] || continue
    printf '%s\n' "$base"
    found=1
  done
  [ -n "$found" ] || printf 'HEAD\n'
}

# Whether a missing path was a tracked FILE in one of the history bases (BACKLOG §378): its former kind is then
# established. A directory, a path git never held, or no repository at all is not established.
git_was_file() {
  local in_repo in_repo_rel base
  repo_path_of "$1" || return 1
  for base in $(history_bases); do
    [ "$(git -C "$in_repo" cat-file -t "$base:$in_repo_rel" 2>/dev/null)" = blob ] && return 0
  done
  return 1
}

task_ref_of() {
  bom_free "$1" | sed -nE '1s/^# (Task )?(ADR-[^: ]+).*/\2/p'
}

# Classify a deleted Markdown file from the first tree that held it. A task's former title identifies the live
# record whose task set must still pass. A symlink blob contains a target path, not the document it used to name.
former_markdown_kind() (
  local in_repo in_repo_rel b copy route
  repo_path_of "$1" || return 1
  copy=$(mktemp -d) || return 1
  trap 'rm -rf -- "$copy"' EXIT
  for b in $(history_bases); do
    case "$(git -C "$in_repo" --literal-pathspecs ls-tree "$b" -- "$in_repo_rel")" in
      '100644 blob '*|'100755 blob '*) ;;
      '') continue ;;
      *) return 1 ;;
    esac
    mkdir -p "$copy/$(dirname "$in_repo_rel")" || return 1
    git -C "$in_repo" cat-file blob "$b:$in_repo_rel" > "$copy/$in_repo_rel" 2>/dev/null || return 1
    f=$copy/$in_repo_rel
    path_facts
    structure=$(unfenced "$f" 2>/dev/null) || return 1
    route=$(route_of)
    case "$route" in
      '') printf 'plain\n' ;;
      task) [ "$tasks_index" = 0 ] && [ "$tasks_dir_lc" = tasks ] && printf 'task:%s\n' "$(task_ref_of "$f")" ;;
    esac
    return
  done
  return 1
)

git_archive_catalog_for() {
  # A deleted catalog (or a record whose whole archive directory was deleted)
  # has no live marker to discover. Walk its ancestor paths in the Git preimage
  # so deletion is checked against the catalog that governed before the edit.
  local repo rel_target rel_dir candidate in_repo in_repo_rel
  repo_path_of "$1" || return 1
  repo=$in_repo
  rel_target=$in_repo_rel
  # The target itself may be a deleted archive directory. Try its historical
  # catalog before walking parents (file targets simply miss this probe).
  local candidates=("$rel_target/README.md") matches=() match
  rel_dir=$(dirname "$rel_target")
  while [ "$rel_dir" != "." ] && [ "$rel_dir" != "/" ]; do
    candidates+=("$rel_dir/README.md")
    rel_dir=$(dirname "$rel_dir")
  done
  # One history read per base, scoped to these exact paths. NUL framing and
  # literal pathspecs preserve spaces, brackets and non-ASCII names without Git
  # quoting. The bases are the session's first HEAD and then HEAD (ADR-060 T6):
  # a record deleted AND COMMITTED this session is gone from HEAD, and only an
  # earlier revision can still say which archive owned it. Unset means HEAD, so
  # every caller that passes nothing keeps the behaviour it had.
  local base
  for base in $(history_bases); do
    while IFS= read -r -d '' match; do
      matches+=("${match#"$base":}")
    done < <(git -C "$repo" --literal-pathspecs grep -l -z -G --threads=1 --no-textconv \
      -e '^\*\*Lifecycle:\*\* Frozen historical ADR records$' "$base" -- "${candidates[@]}" 2>/dev/null)
    [ "${#matches[@]}" -gt 0 ] && break
  done
  [ "${#matches[@]}" -gt 0 ] || return 1
  # git grep orders paths lexically; ownership still belongs to the nearest catalog.
  for candidate in "${candidates[@]}"; do
    for match in "${matches[@]}"; do
      if [ "$candidate" = "$match" ]; then
        printf '%s/%s\n' "$repo" "$candidate"
        return 0
      fi
    done
  done
  return 1
}

# Whether a record's own id is compatible with the task's: a task naming `ADR-<id>` is owned only by that record, and a
# record or task with no id is not ruled out by it.
named_by_task() {
  local candidate_id
  candidate_id=$(bom_free "$1" | sed -nE '1s/^# (ADR-[^: ]+).*/\1/p')
  [[ -z "$adr_ref" || -z "$candidate_id" || "$adr_ref" == "$candidate_id" || "$adr_ref" == "$candidate_id"-* ]]
}

collect_owning_adrs() {
  local search_dir="$1" candidate
  for candidate in "$search_dir"/*.md; do
    named_by_task "$candidate" || continue
    is_adr "$candidate" && candidates+=("$candidate")
  done
}

is_adr() {
  local text
  text=$(unfenced "$1")
  grep -q '^## Existing Primitives Audit' <<< "$text" && grep -q '^## Decision' <<< "$text" \
    && grep -q '^## Alternatives Considered' <<< "$text" && grep -q '^## Consequences' <<< "$text"
}

is_architecture() {
  local markers text
  text=$(unfenced "$1")
  if grep -q '^# Architecture:' <<< "$text" \
    && grep -qE '^\*\*(Tier|Gate command|Last full audit):\*\*|^## (Module Map|Dependency Contracts|Concept Ownership \(DRY\)|Composition Root|Test Doubles|Trust & Data Boundaries|Superseded)$' <<< "$text"; then
    return 0
  fi
  markers=$(grep -cE '^\*\*(Tier|Gate command|Last full audit):\*\*|^## (Module Map|Dependency Contracts|Concept Ownership \(DRY\)|Composition Root|Test Doubles|Trust & Data Boundaries|Superseded)$' <<< "$text")
  [ "$markers" -ge 3 ]
}

# The directory facts of "$f" the routing reads: parent_dir, tasks_dir_lc, and tasks_index for a tasks index.
# A tasks index (`tasks/README.md`) is derived from its task files (§10), and its
# `# ADR-064 tasks` title reads as a record's (BACKLOG §285); see the record arm.
# Both names case-insensitive, like `base_lc` (CLAUDE.md §7; Codex review of 12a1341).
# The directory as the filesystem names it, so `tasks/./T1.md` is in `tasks/` (Codex review of 9fcee428); a deleted
# file's directory may be gone, and is then read as written. CDPATH is cleared: under it, cd prints where it went, and
# that line became part of the directory (Codex review of 53c6d167).
path_facts() {
  tasks_index=0
  parent_dir=$(CDPATH= cd -- "$(dirname "$f")" 2>/dev/null && pwd) || parent_dir=$(dirname "$f")
  tasks_dir_lc=$(basename "$parent_dir" | tr '[:upper:]' '[:lower:]')
  [[ "$base_lc" == readme.md && "$tasks_dir_lc" == tasks ]] && tasks_index=1
}

# Which gate a Markdown file's path and text route it to, the conditions of the gate chain below (each arm's comment there
# says why): postmortem, record, task, spec or architecture; nothing when no arm claims it. Reads f, base, base_lc,
# tasks_dir_lc, tasks_index and structure. A deleted file's former text uses the same rules in former_markdown_kind.
route_of() {
  if [[ "$f" == */docs/postmortems/*.md ]] || is_postmortem "$f"; then
    echo postmortem
  elif [ "$tasks_index" = 0 ] \
    && { [[ "$base" == ADR-*.md ]] || is_adr "$f" \
    || { grep -qE '^# ADR-[0-9]' <<< "$structure" \
         && ! grep -qE '^# (Task )?ADR-[A-Za-z0-9._-]*[- ]T[0-9]+' <<< "$structure"; }; }; then
    echo record
  elif { [ "$tasks_dir_lc" = tasks ] && [[ "$base_lc" == *.md ]]; } || grep -qE '^# Task ADR-[A-Za-z0-9._-]+' <<< "$structure" \
    || grep -qE '^# (Task )?ADR-[A-Za-z0-9._-]*[- ]T[0-9]+' <<< "$structure"; then
    echo task
  elif [[ "$f" == */docs/specs/*.md ]] \
  || { grep -q '^## Facts' "$f" 2>/dev/null && grep -q '^## Grill Log' "$f" 2>/dev/null; }; then
    echo spec
  elif [[ "$base_lc" == "architecture.md" ]] \
  || is_architecture "$f"; then
    echo architecture
  fi
}

# ADR-120 T15: a test file edited this session that a task's lock may hold. A lock hashes test bodies in the files a task's
# Tests table names (record.py snapshot_lock), so only a task whose Tests table names the file can lock a body in it; one
# that lists it under Affected Files cannot, and is not gated (measured 2026-10-21: plugin/bin/adr-next is named by 25 task
# files, all as an affected file, and gating each made one boundary dispatch take 90 s). The candidates are the task files
# whose text names the path; a candidate is kept when the path appears after any line that opens a `## Tests` heading and
# before the next `## Verification Log` or `## Mutation Log` heading (a cell written from the record, `../repo/<path>`, ends
# in the same path). That is every row form record.py's parser reads in a Tests section (an escaped pipe in a cell, no
# leading pipe, an indented row: the review of e3764d1a) and more. A heading is judged on `unfenced`'s reading of the file,
# record.py's fence grammar, where a fenced line is blank, so a fenced `## Verification Log` inside the Tests section does
# not end it (the review of 82e1e203); the path itself is looked for on the file's own lines, fenced or not, line for line.
# No heading end is anchored and `unfenced` drops a CR, so a CRLF task or a trailing non-breaking space still opens the
# section (the review of 42796035). It
# over-gates rather than misses. Only the two log sections end the span, because their rows name gates such as
# plugin/bin/adr-verify in nearly every task. A candidate that cannot be read is kept: unsure is gated. Those tasks are
# gated as themselves, their owning record resolved as for any task, and what they say about THIS file's locked tests is
# the advice: which task, which test, and the relock. At the commit and turn-end boundaries only: a test is edited many
# times before the change is reviewed, and the relock waits for the review. Said on stderr, where the batch reads
# findings. A task not claimed done has no lock to withhold, and says nothing.
tests_naming() {
  local root="$1" task
  while IFS= read -r -d '' task; do
    [ -r "$root/$task" ] || { printf '%s\0' "$task"; continue; }
    QH_LOCK_PATH="$2" awk '
      BEGIN { path = tolower(ENVIRON["QH_LOCK_PATH"]); n = split(path, parts, "/"); leaf = parts[n] }
      NR == FNR { shown[FNR] = tolower($0); next }
      shown[FNR] ~ /^##[ \t]+(verification log|mutation log)/ { tests = 0; next }
      shown[FNR] ~ /^##[ \t]+tests/ { tests = 1; next }
      tests {
        line = tolower($0); gsub(/\\/, "/", line)
        if (index(line, path) || (line ~ /\/\.\.?\// && index(line, leaf))) { found = 1; exit }
      }
      END { exit found ? 0 : 1 }
    ' <(unfenced "$root/$task" fences) "$root/$task" && printf '%s\0' "$task"
  done
}

lock_drift() (
  local in_repo in_repo_rel task said line record cleared private pass=${QUALITY_HARNESS_ADR_LEDGER-}
  if [ "$boundary" = PostToolUse ]; then
    # Only ledger-aware callers request the private deferred status. The host still sees exit 0.
    [ "${QH_REPORT_LOCK_DEFERRAL-}" = 1 ] && return 75
    return 0
  fi
  repo_path_of "$1" || return 0
  while IFS= read -r -d '' task; do
    if [ -z "$pass" ] && private=$(mktemp -d); then
      pass="$private/adr"
      trap 'rm -rf -- "$private"' EXIT
    fi
    # The nested scan leaves its full owner key for line deduplication. A failed
    # handoff must never let a different owner's identical line suppress this one.
    record="" cleared=0
    if [ -n "$pass" ] && { : > "$pass.key"; } 2>/dev/null; then cleared=1; fi
    said=$(QH_LOCK_DRIFT_FILE="$in_repo_rel" QUALITY_HARNESS_ADR_LEDGER= QH_LOCK_DRIFT_PASS="$pass" "$BASH" "${BASH_SOURCE[0]}" "$in_repo/$task" LockDrift 2>&1)
    if [ "$?" -gt 1 ]; then
      say_unproven "UNPROVEN: could not check locks for $in_repo_rel in $task: $said"
      continue
    fi
    if [ "$cleared" = 1 ]; then IFS= read -r record < "$pass.key" 2>/dev/null || record=""; fi
    while IFS= read -r line; do
      line=${line%$'\r'}; line=${line#"${line%%[![:space:]]*}"}
      if [ -n "$record" ]; then
        grep -Fqx -- "$record"$'\t'"$line" "$pass.drift" 2>/dev/null && continue
        { printf '%s\t%s\n' "$record" "$line" >> "$pass.drift"; } 2>/dev/null || :
      fi
      printf 'lock drift: %s\n' "$line" >&2
    done < <(printf '%s\n' "$said" | grep -F -- 'locked test `')
  done < <(git -C "$in_repo" grep --untracked -l -z -F -i --threads=1 --no-textconv -e "${in_repo_rel##*/}" -- 'tasks/*.md' '*/tasks/*.md' 2>/dev/null \
    | tests_naming "$in_repo" "$in_repo_rel")
  return 0
)

# ADR-120 T15: a spec the gate skips: one git marks `linguist-generated`, or one the project lists under `ignore`. Only a
# positive answer skips, so a missing node, a refused declaration or a repository git cannot read leaves the spec gated; a
# refusal is said, because the project believes something is skipped that is not.
spec_skipped() {
  local verdict status
  command -v node >/dev/null 2>&1 || return 1
  verdict=$(node "$SCRIPT_DIR/spec-skip.mjs" "$1" 2>/dev/null); status=$?
  [ "$status" -eq 2 ] && say_unproven "$verdict"
  [ "$status" -eq 0 ]
}

archive_readme=$(archive_catalog_for "$f")
if [ -z "$archive_readme" ]; then
  # Batch argument 3 is a completed read of these same historical candidates.
  # A missing argument keeps the standalone lookup; empty means no catalog found.
  if [ "${3+x}" = x ]; then archive_readme=$3
  else archive_readme=$(git_archive_catalog_for "$f")
  fi

fi
deleted_task_ref=''
if [ -z "$archive_readme" ]; then
  # Missing is could-not-look (ADR-005 / F-15), never a clean skip. Unreadable
  # existing files still fall through: -f is true, ADR-*.md can match by name,
  # and the UNPROVEN arm below names a file that exists but cannot be read.
  if [[ ! -f "$f" && "$base_lc" == *.md ]]; then
    former=$(former_markdown_kind "$f")
    case "$former" in
      plain) exit 0 ;;
      task:?*) [ -d "$(dirname "$f")" ] && deleted_task_ref=${former#task:} ;;
    esac
  fi
  if [ ! -f "$f" ] && [ -z "$deleted_task_ref" ]; then
    # A known deleted non-Markdown file still has a lock to check if a task names
    # it. A directory, a path Git never held, and a Markdown name whose former text
    # is unread or was an artifact keep their could-not-look: their role is not established here.
    # Batch argument 4 is the same answer, read in the batch's one history query; absent, ask git here.
    case "$base_lc" in
      *.md) ;;
      *.*) if [ "${4+x}" = x ]; then [ "$4" = file ]; else git_was_file "$f"; fi && { lock_drift "$f"; exit $?; } ;;
    esac
    say_unproven "$(printf 'UNPROVEN: could not classify %s' "$f")"
    exit 0
  fi
  case "$f" in
    *.md) ;;
    *) lock_drift "$f"; exit $? ;;
  esac
fi
path_facts
# Titles are read from the unfenced text: a record's or a task's title is its own,
# never an example's (BACKLOG §297).
route=""
if [ -n "$deleted_task_ref" ]; then
  route=task
elif [ -z "$archive_readme" ]; then
  structure=$(unfenced "$f" 2>/dev/null)
  route=$(route_of)
fi
if [ -n "$archive_readme" ]; then
  gate="adr-retire-check"
  out=$("$BIN/adr-retire-check" "$archive_readme" 2>&1); rc=$?
elif [ "$route" = postmortem ]; then
  gate="postmortem-verify"
  out=$("$BIN/postmortem-verify" "$f" 2>&1); rc=$?
# ...or a file whose TITLE says it is a record. Reported 2026-09-09 (BACKLOG §190):
# §185 stopped legacy records being misrouted to the task branch, and nothing
# claimed them instead — so the commit boundary went SILENT on records that fail
# adr-lint when it is invoked directly. That traded a false failure for no
# failure, which is the worse direction. `is_adr` requires a section half of any
# older corpus predates, and those corpora also name records without the `ADR-`
# prefix, so neither existing arm sees them. The title does — with the same
# `-T<n>` discriminator §185 used, so a task is still a task — or ` T<n>`, the id spelled with a space (BACKLOG §381 item 12).
# ⚠ NOT A TASKS INDEX. `tasks/README.md` is titled `# ADR-064 tasks`, which the
# title test below reads as a record, so adr-lint was handed the index itself and
# answered not-recognised as UNPROVEN on every commit that touched one (BACKLOG
# §285). The index is derived from the task files (§10); it falls through to the
# task arm, which lints the record that owns it.
elif [ "$route" = record ]; then
  gate="adr-lint"
  out=$(run_adr_lint "$f" 2>&1); rc=$?
# A TASK, and the `Task ` prefix is the signal — it used to be parsed and thrown
# away. Reported 2026-09-08 from a 77-record corpus where this produced 34 false
# failures in one commit (BACKLOG §185): `is_adr` requires `## Existing Primitives
# Audit`, a section that post-dates half of any older corpus, so every record
# without it fell through to here — and a record titled `# ADR-001: …` matched
# `^# (Task )?ADR-`. It was then told its owning ADR was missing, while the record
# IS the ADR. Section presence is not a proxy for record-ness; the title is.
# An index goes HERE, whatever its path looks like: a relative `tasks/README.md`
# has no slash before `tasks/`, and excluding it above sent it nowhere.
# A file in `tasks/` ITSELF, never one nested below it: bash's `*` crosses `/`, so `*/tasks/*.md` claimed
# `bench/tasks/<fixture>/base/guide.md` and said its owning ADR was missing (an outside report, 2026-10-14; work-next
# learned the same about Ansible's `roles/*/tasks/files/notes.md`, ADR-099). A task title still claims a file anywhere,
# its id spelled `-T<n>` or ` T<n>`, as the record arm above excludes both (the review of v3.8.35..e957da1e).
elif [ "$route" = task ]; then
  # Resolve the ADR id from the task itself. Never pick the first nearby ADR: a wrong green
  # verdict is worse than an explicit ambiguity failure.
  tdir=$parent_dir; parent=$(dirname "$tdir")
  adr_ref=${deleted_task_ref:-$(task_ref_of "$f")}
  candidates=()
  shopt -s nullglob
  # Never above the repository: one directory up from a top-level folder is outside it, and a record another session left
  # there (the shared temp directory, 2026-10-19) is not this task's owner. That holds for the first search as well as the
  # widened one: a task at the repository's root has its parent outside it (the Codex review of aae06d72..90b9ceaf).
  # Outside any repository both searches stand.
  top=$(git -C "$tdir" rev-parse --show-toplevel 2>/dev/null) || top=''
  in_repository() { [ -z "$top" ] || [[ "$(cd "$1" 2>/dev/null && pwd -P)/" == "$(cd "$top" 2>/dev/null && pwd -P)/"* ]]; }
  if in_repository "$parent"; then collect_owning_adrs "$parent"; fi
  # A record that owns its own directory is unambiguous inside it. Widening to
  # the directory above pulls in every unrelated record, and the id filter can
  # only rescue that when every one is titled `# ADR-<id>`: measured 2026-08-25,
  # a repository using date-named records reported "found 22" for a task whose
  # owner sat right beside its tasks/ directory. Widen only when the record is
  # genuinely not there.
  if [ "${#candidates[@]}" -eq 0 ]; then
    widen=$(dirname "$parent")
    if in_repository "$widen"; then
      # The record BESIDE the directory owns it, `docs/adr/<slug>.md` for `docs/adr/<slug>/tasks/`, as adr-lint pairs them.
      # Widening past it counted every record in docs/adr: "found 23" from a date-named corpus (an outside report, 2026-10-20).
      sibling="$widen/$(basename "$parent").md"
      # The id filter every other candidate meets applies to it too (the Codex review of cdcfcf84..290669db).
      if [ -f "$sibling" ] && named_by_task "$sibling" && is_adr "$sibling"; then
        candidates=("$sibling")
      else
        collect_owning_adrs "$widen"
      fi
    fi
  fi
  shopt -u nullglob
  if [ "${#candidates[@]}" -ne 1 ]; then
    # An index whose owner cannot be told apart has nothing of its own to report:
    # the ownership finding belongs to its task files, which carry it at commit.
    # Said by the index it would replace one noise line with another (§285).
    [ "$tasks_index" = 1 ] && exit 0
    # Ownership is a SET property too: mid-sequence the owning ADR may simply
    # not be written yet, which is the same legitimate incompleteness the
    # boundary rule below exists for.
    if [ "$boundary" = "PostToolUse" ]; then
      printf 'facts-first gate (ADR ownership) not satisfied yet for %s: expected exactly one owning ADR%s, found %s. Nothing is blocked, and it is not checked again until the file changes.\n' \
        "$f" "${adr_ref:+ ($adr_ref)}" "${#candidates[@]}"
      exit 0
    fi
    printf 'facts-first gate FAILED (ADR ownership) for %s: expected exactly one owning ADR%s, found %s.\n' \
      "$f" "${adr_ref:+ ($adr_ref)}" "${#candidates[@]}" >&2
    exit 0
  fi
  gate="adr-lint"
  out=$(run_adr_lint "${candidates[0]}" "$tdir" 2>&1); rc=$?
  if [ "$boundary" = LockDrift ]; then
    [ -z "$out" ] || printf '%s\n' "$out"
    exit "$rc"
  fi
elif [ "$route" = spec ]; then
  # facts-first spec (structure-only draft gate while authoring; --spec stays a deliberate step)
  if spec_skipped "$f"; then exit 0; fi
  gate="spec-verify --draft"
  out=$("$BIN/spec-verify" --draft "$f" 2>&1); rc=$?
elif [ "$route" = architecture ]; then
  gate="arch-lint"
  out=$("$BIN/arch-lint" "$f" 2>&1); rc=$?
fi

if [ -z "$gate" ]; then
  # Two different misses, on two different streams, and the stream is the contract.
  #   UNPROVEN        could-not-look. STDERR, via say_unproven, so it survives the
  #                   batch boundary, which takes its findings from stderr.
  #   not-recognised  a real observation: this file was read and is not a QH record.
  #                   STDOUT, for a caller that asks about one file directly. The
  #                   batch boundary parses stdout as JSON lines ONLY and so drops it
  #                   — deliberately: on stderr, every commit touching any Markdown
  #                   file would report a "failure" about a file that is fine.
  # ⚠ This comment used to say a miss "is a named state … at commit". For
  # not-recognised it was named to nobody there, and every test merged the two
  # streams, so nothing could tell (audit 2026-09-18, B8). Never a PostToolUse
  # finding for a file that is not a QH record (ADR-053 T4). Corpus gates do not run.
  if [ ! -e "$f" ] || [ ! -r "$f" ]; then
    say_unproven "$(printf 'UNPROVEN: could not classify %s' "$f")"
    exit 0
  fi
  if [ "$boundary" = "PostToolUse" ]; then
    exit 0
  fi
  printf 'not-recognised: %s is not a QH record or task\n' "$f"
  exit 0
fi
[ "$rc" -eq 0 ] && exit 0

# A GATE THAT COULD NOT RUN HAS NOT FOUND ANYTHING (ADR-005; ADR-046 T1). Every
# gate dispatched here reserves one exit code for "nothing was checked" — its
# lib missing beside a copied bin/, a bound test that could not start — and
# until 2026-09-11 that code fell through to the finding text below: "adr-lint is
# not satisfied … Fix the artifact, not the gate", about a record the gate never
# opened. The code is the GATE'S, read from its Exit block and verified by running
# each gate with its lib removed (ADR-045 T4):
#
#   adr-lint 2 · arch-lint 2 · adr-retire-check 2 · spec-verify 4 ·
#   postmortem-verify 2
#
# The line is the UNPROVEN vocabulary the rest of this file already uses, and
# it exits 0 like everything else here. The stream is say_unproven's, so a
# commit/completion consumer that reads stderr (runArtifactGates) sees it.
unrun_exit() {
  case "$1" in
    "spec-verify --draft") printf '4' ;;
    adr-lint|arch-lint|adr-retire-check|postmortem-verify) printf '2' ;;
    *) printf '' ;;
  esac
}
if [ -n "$(unrun_exit "$gate")" ] && [ "$rc" -eq "$(unrun_exit "$gate")" ]; then
  # The gate's own sentence, which says WHY it could not run; its first line
  # when it wrote none (stderr is merged into $out above, and on this path the
  # gates write nothing to stdout).
  reason=$(printf '%s\n' "$out" | grep -m1 'could not run' || printf '%s\n' "$out" | head -n1)
  say_unproven "$(printf 'UNPROVEN: %s could not run (exit %s): %s' "$gate" "$rc" "$reason")"
  exit 0
fi
# adr-lint's exit 3 is [UNPROVEN]: nothing blocks, and something its verdict rests on could not be
# read (BACKLOG §350 C8). It is not "not satisfied": that would report a finding it did not make.
if [ "$gate" = "adr-lint" ] && [ "$rc" -eq 3 ]; then
  reason=$(printf '%s\n' "$out" | grep -m1 'unproven:' | sed 's/^ *unproven: //' || true)
  say_unproven "$(printf 'UNPROVEN: adr-lint could not decide (exit 3): %s' "${reason:-it said nothing}")"
  exit 0
fi

# NOTHING HERE REFUSES A CALL. Every boundary informs; the decision stays with
# the agent and its owner.
#
# This boundary was the first to change, for a reason that turned out to apply
# everywhere: the write has already happened and a PostToolUse hook cannot undo
# it, so refusing cost the turn and protected no file. The rest followed once
# blocking had refused legitimate work six times across three projects in a day.
# An agent that loses turns to a gate learns to route around the gate.
#
# adr-lint and adr-retire-check were already relaxed here for a narrower reason —
# they judge a SET, and mid-sequence that set is legitimately incomplete: a
# contract row names T3 before T3 is written, an index cannot list files nobody
# has written yet. Measured 2026-08-25: three consecutive writes of one ADR-028
# task set, each blocked on the absence of the next file. The findings were right
# and the moment was wrong.
#
# That turned out to be true of every gate here, not only those two. Across the
# five gates there are 112 distinct failure messages and no severity concept
# anywhere, so a missing `## Consequences` stopped a turn exactly as hard as a
# fabricated `done` status.
if [ "$boundary" = "PostToolUse" ]; then
  printf '%s is not satisfied yet for %s.\n\n%s\n\nFix it now while it is small, or note why it stands. Nothing is blocked — this is what the gate sees, not a refusal.\n' \
    "$gate" "$f" "$out"
  exit 0
fi

# Advisory, like every other finding this harness reports. It names what it
# found and leaves the decision where it belongs; it does not refuse the call.
printf '%s is not satisfied for %s:\n\n%s\n\nFix the artifact, not the gate.\n' \
  "$gate" "$f" "$out" >&2
exit 0
