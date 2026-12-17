# Contributing to Quality Harness

[CLAUDE.md](CLAUDE.md) is the repository rulebook. [AGENTS.md](AGENTS.md)
points other agents to it. Read both before editing. The [backlog](docs/BACKLOG.md)
tracks cases where the checks themselves needed repair.

## Build from a checkout

Build from a Git checkout with Go 1.27 or newer. The installer uses a new directory
so it cannot overwrite an existing plugin.

```bash
bash go/install.sh --full ./core/bin/plugin
./core/bin/plugin/bin/qh --help
./core/bin/plugin/bin/adr-verify --help
claude --plugin-dir ./core/bin/plugin
```

Use the staged build for local changes. Loading `plugin/` directly can fetch
the last published binary for the manifest version. That binary may predate
the checkout’s hook arguments. A parallel branch brief can also start before
the first download finishes. The staged build includes the matching binary.

`core/cmd/qh-stage` assembles the local plugin and the release payload from the
same templates. Both profiles include the root `LICENSE` and `NOTICE` files
and the native dependencies’ `THIRD_PARTY_NOTICES.txt`.

The source tree under `plugin/` also holds historical Python and Node programs
used by the maintainer tests. Those programs stay out of both installations.
The workflow files run in Claude Code's workflow host.

Use `--plugin` to test the marketplace default for the manifest version.
See [core and full profiles](docs/CORE-PROFILE.md) for the major-version change.
When adding plugin files, remember that local staging reads working bytes for
paths listed in the Git index. Verify the installed files as well as the source.

## Check a change

Use the repository's working-tree tools. The maintainer suite needs Node.js 24,
Python 3.12, Ruff 0.15.6 and Go. CI also runs the Claude Code validator.
The [workflow](.github/workflows/selftest.yml) gives the platform setup.

1. Reproduce the failure with a focused test. Before changing an existing test,
   run `python3 scripts/test-locks.py tests/<file>.test.mjs` and preserve locked bodies.
2. Run the affected tests. Check the mutation catalogue with `node scripts/mutate.mjs --stale`.
   To exercise a fault locally, use a unique part of its label from `tests/mutations/`.
   For example, `node scripts/mutate.mjs --case 'skills: spec-write audits the class' --require-red`
   should name the test that catches the change.
3. Run `bash scripts/selftest.sh` after the last edit. Inspect all diagnostics and the exit code.
   Follow the separate release procedure in [CLAUDE.md](CLAUDE.md) for a release candidate.

The JavaScript coverage job reports top-level maintainer scripts separately from
the aggregate. It lists files that the in-process measurement cannot see.
The Linux selftest also runs a focused check for unasserted postmortem diagnostics.
It exercises the retained Python comparison tool. The native implementation has
its own tests.
