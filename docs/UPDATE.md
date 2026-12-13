# Update

Installing is two lines and rarely goes wrong. Updating is where the silent failures live: a copy
that stayed old, a Desktop registration that never moved, a bare name that reaches last month's
gate. This page is those failures, with the check that catches each.

Measured on 2026-09-04 against plugin 2.64.0 and Claude Code 2.1.260 unless a line says
otherwise.

## Upgrading from version 4

Version 5 switches the marketplace installation to [core](CORE-PROFILE.md).
Existing records and evidence stay in your repository. Check these settings
before you upgrade.

- **Commands.** Core keeps `qh`, `adr-lint`, `adr-next`, `adr-verify` and
  `qh-check`. For other launchers, use `qh <command>`, such as `qh adr-debt`.
- **MCP.** Set the command to the absolute path of `bin/qh` and pass
  `qh-mcp` as a separate argument. See [client examples](mcp.md).
- **Automation.** Core keeps the reviewer and ledger guards. Skills, agents,
  templates, workflows, automatic briefings and post-edit checks require
  the [full profile](CORE-PROFILE.md#full-profile). Build it from the matching
  Git tag and disable the marketplace plugin before loading that build.
- **Check history.** The first `qh-check` after upgrading reruns an older pass,
  even on an unchanged tree. It keeps the old records. Subsequent runs can
  reuse a result scored by the current rules.

## When there is one

Releases are tagged on GitHub — <https://github.com/D3-lt/quality-harness/releases> — and every
release bumps `version` in the plugin manifest, which is the only thing Claude Code compares. A
change that does not bump it is not an update, and a bump with nothing shipped is not one either;
the release notes say which happened.

Third-party marketplaces have auto-update **off** by default (Claude Code's documentation), so
nothing fetches a new version for you unless you turn it on under `/plugin` → Marketplaces.

## Update

In a session:

```text
/plugin marketplace update quality-harness
/plugin update quality-harness@quality-harness
```

From a shell:

```bash
claude plugin marketplace update quality-harness
claude plugin update quality-harness@quality-harness
```

The first refreshes the catalogue; the second installs what it now lists. `claude plugin update`
says it itself: **restart required to apply**. In a running session, `/reload-plugins` does the
same, and `/reload-plugins --force` if it warns about the prompt cache.

The marketplace pins a complete release ZIP and its checksum. A new version is advertised only after that ZIP is public
and a cold install has been checked; the previous bundle remains selected while a candidate is building. Updating the
catalogue and plugin brings the matching native core with it. Hooks perform no separate core download.

## Check it took

```bash
claude plugin list          # Version: must be the one you expected
adr-lint --version          # the copy a bare name reaches, with its directory
```

The second line is the one that matters. `Version:` in `plugin list` says what is *installed*;
`adr-lint --version` says what *runs* when you type the name, and on a machine that ever had a
standalone copy the two can differ. Read the path it prints.

## What an update leaves behind

**Every previous version stays on disk.** Claude Code installs the new version beside the old
under `~/.claude/plugins/cache/quality-harness/quality-harness/<version>/` and points
`~/.claude/plugins/installed_plugins.json` at the new one. Measured on this machine on
2026-09-04: sixty-four version directories, 80 MB, after about two weeks of releases.
`claude plugin prune` does not touch them — it removes unused *dependencies*. Deleting every
directory except the one `installed_plugins.json` names is safe; the forwarders below resolve the
newest by reading that file first.

**Move old launchers to the new bundle.** From the updated plugin's session,
preview the changes and then install forwarders. If a standalone copy shadows
`qh`, use the new bundle's absolute `bin/qh` path for both calls.

```bash
qh sync-standalone --link
qh sync-standalone --link --apply
```

Forwarders find the active installation on each call. If you use `--apply`
alone, new launchers pin the current bundle and still need that directory on
disk. For scripts you maintain, replace calls like `node …/scripts/work-next.mjs`
with `qh work-next`, and invoke gates such as `adr-lint` directly. Use
`qh --help` for the list of commands.

## Claude Desktop after an update

In `claude_desktop_config.json`, set the command to the new bundle's absolute
`bin/qh` path and use `"args": ["qh-mcp"]`. Remove any old interpreter or script
arguments. On Windows, use the Git Bash command in [mcp.md](mcp.md).
A path inside the plugin cache pins the named version. Update that path
when you upgrade. If you build locally, point the client at the new output
directory after each build.

Run the [stdio probe](mcp.md) against the new path and restart Desktop so
it reads the changed configuration.

## Records after an update

An update never invalidates evidence. A Verification Log entry binds a run to the **fence it ran**
— date, sha, exit code, a digest of the command — and no gate version appears in it, so a newer
`adr-verify` reads every older entry as it was.

An updated gate can flag a problem in a record that passed previously. Read the
findings and the exit code to distinguish errors from advice. **Never edit a log
to satisfy a new advisory.** Re-run on a clean tree or explain why you left the row.

## Rolling back

`claude plugin install` takes no version argument (its `--help` on 2.1.260 offers none), so there
is no supported pin. Two things that do work:

- **One session on an older cached copy**, without touching the install:

  ```bash
  claude --plugin-dir ~/.claude/plugins/cache/quality-harness/quality-harness/<version>
  ```

  A `--plugin-dir` plugin with the same name as an installed one wins for that session.
- **Report first.** If the new version is wrong about your corpus, the fastest fix is an issue
  with the gate's output pasted in; the project treats "a check people learn to ignore" as worse
  than no check, and a wrong finding is the defect it most wants to hear about.

## Updating a checkout you develop in

After updating the checkout, follow the [local build instructions](INSTALL.md#developing-the-plugin-itself)
with a fresh directory. Use that directory's `bin/` paths for verification.
The maintainer gate is `bash scripts/selftest.sh`.
