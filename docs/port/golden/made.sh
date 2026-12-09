# golden/made.sh — sourced by compare.sh and compare-next.sh: the fixture copy and the git isolation they share.
#
# Both guard one defect, seen 2026-12-08 on a worktree (a commit took it): the fixture's files staged into the CALLER's
# index, as renames of the tracked *.trailing-dot names. Two routes reached it:
# - the copied tree held the repository's own `.git` (compare.sh run over this checkout, which holds the negative
#   fixture): the copy's `git init` and `git add -A` then went through that gitfile into the real index. made drops
#   the copy's .git before its own git starts, and the scripts copy only a fixture whose docs/adr holds a trailing-dot
#   name, so this checkout is never copied;
# - an inherited GIT_INDEX_FILE or GIT_DIR (a script started from a git hook, or by a tool that exports them).
#   isolate_git unsets every variable through which git names another repository (git's own list,
#   `git rev-parse --local-env-vars`).
isolate_git() { local v; for v in $(git rev-parse --local-env-vars); do unset "$v"; done; }
# needs_made REPO: its corpus (docs/adr) holds a tracked <name>trailing-dot, so it is read from a made copy.
needs_made() { [ -n "$(find "$1/docs/adr" -name '*.trailing-dot' -print -quit 2>/dev/null)" ]; }
# A Windows checkout refuses a name that ends in a dot, so a fixture that needs one tracks it as <name>trailing-dot
# (tests/windows-names.test.mjs). made SRC DST copies the fixture (its .git left behind), makes each real name and
# stages the copy in its own git; it prints the reason and returns 1 where this filesystem or git cannot hold the name.
# It touches no other repository's index whatever the environment holds (tests/golden-made.test.mjs).
made() {
  cp -R "$1" "$2" && rm -rf -- "$2/.git" || { echo "could not copy the fixture"; return 1; }
  while IFS= read -r -d '' f; do
    t=${f%trailing-dot}; mv -- "$f" "$t" || { echo "could not make $(basename "$t")"; return 1; }
    ls -a "$(dirname "$t")" | grep -Fxq -- "$(basename "$t")" || { echo "this filesystem does not keep the name $(basename "$t")"; return 1; }
  done < <(find "$2" -name '*.trailing-dot' -print0)
  err=$(isolate_git && cd "$2" && git init -q && git add -A 2>&1) || { echo "git cannot stage it here: $err"; return 1; }
}
