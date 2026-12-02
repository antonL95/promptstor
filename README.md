# PromptStor

> **This project has stopped. The repository is archived and read only.** The code stays here under the MIT licence for anyone who wants to learn from it or reuse it. There is no release and no support, and the safety of backup and restore was not proven on real machines. The rest of this README describes the code as it was when work stopped.

## Why we stopped

PromptStor set out to keep the setup of several coding agents the same. We stopped in December 2026, before the first release, for these reasons:

- **We would not use it enough ourselves.** Syncing is also a time to clean up and decide what is worth keeping. Asking an agent to do that takes about the same effort and allows more judgment.
- **The common part is being solved elsewhere.** Most agents now read `AGENTS.md`, shared skill folders are spreading, and several agents can import a setup from others. A link between files is often enough for the rest.
- **Other tools already exist.** rulesync and Ruler, among others, cover much of the same ground.
- **What is left is hard to share.** Hooks, permissions and subagents differ between agents, and the formats keep changing. Copying them back and forth can lose details. We found few requests for it.
- **A version for teams was not convincing.** Teams share project files through git. We also looked at checking skills and MCP servers for safety. Scanners are unreliable, the market is crowded, and we found no proof that small teams would pay.

We did not measure how many people simply ask an agent to do the copying, so part of this is judgment.

## What it does

PromptStor is an open source command line tool that keeps the instructions of your coding agents in one library. It works with Claude Code, Codex, Gemini CLI, Antigravity, opencode and Cursor. It covers rules, skills, commands, subagents, permissions, hooks and MCP servers.

It imports what each installed tool already has, writes the library back in each tool's own format, backs up files before it changes them, and reports drift when a file no longer matches. It owns only the parts it wrote. Everything else in your configuration files stays as it is.

## Install

No release was published, so there is nothing to download. With Go 1.27, build it from the source:

```sh
go build -o promptstor ./cmd/promptstor
```

Move `promptstor` to a permanent folder on your `PATH` before the first run. Edit guards, the MCP server entry and scheduled checks record where the binary is.

## First run

After the first run, the rules and skills of one agent are available in the others. Start with a dry run. It asks which agent you use most, shows the summary and stops without writing anything.

```sh
promptstor doctor --dry-run
```

When the summary looks right, run it for real.

```sh
promptstor doctor
```

The styled screens below appear when both stdin and stdout are a terminal and `TERM` is not `dumb`. With `--yes`, `--json`, piped output or without a terminal, the output stays plain text. `NO_COLOR` turns colour off, which is how the screens are shown here.

Until PromptStor starts writing, Ctrl+C or Esc cancels with exit code 130 and nothing is written. A kill signal such as `SIGTERM` ends it by that signal.

### 1. Choose your primary agent

PromptStor lists the coding agents it found. Pick the one you use most with the arrow keys and Enter. Every agent receives the shared library whichever one you pick. Your choice decides whose version is used when two agents have different versions of the same item. The cursor starts on the agent with the most items.

```
✓ Looking for coding agents
 PromptStor  first run · 5 agents found

✓ Reading 5 agents' setup
Which agent do you use most?
PromptStor gathers the rules, skills and commands of every agent into one
library and gives the whole library back to each of them. When two agents have
different versions of the same item, this one's version is used.

  Antigravity   0 items
▌ Claude Code   36 items
  Codex         24 items
  Gemini CLI    12 items
  opencode      4 items

↑↓ move  enter choose  esc cancel
```

### 2. Read one summary

```
Here is what PromptStor will do
Every agent gets everything shared. Where two disagree, Claude Code's version
is used.
╭─────────────┬─────────────┬─────────┬────────────┬──────────┬─────────────╮
│             │ Claude Code │ Codex   │ Gemini CLI │ opencode │ Antigravity │
├─────────────┼─────────────┼─────────┼────────────┼──────────┼─────────────┤
│ Rules       │ 16 +3       │ 3 +16   │ 0 +19      │ 0 +19    │ 2 +17       │
│ Skills      │ 14 +2       │ 0 +16   │ 2 +14      │ 0 +16    │ 0 +16       │
│ Commands    │ 3           │ 0 ✗3    │ 0 +3       │ 0 +3     │ 0 +3        │
│ Denies      │ 1           │ 0 ✗1    │ 0 +1 part  │ 0 +1     │ 0 +1 part   │
│ Permissions │ 1 stays     │ ─       │ ─          │ ─        │ ─           │
│ MCP servers │ 5 stays     │ 3 stays │ ─          │ ─        │ ─           │
│ Hooks       │ 3 stays     │ ─       │ ─          │ ─        │ ─           │
╰─────────────┴─────────────┴─────────┴────────────┴──────────┴─────────────╯
  n has today · +n gains · part only partly · ✗n cannot take · stays not shared
╭────────────────────────────────────────────────────────────────╮
│  DIFFERS   2 items · Claude Code's version replaces the others │
│  SKIPPED   97 items in files managed elsewhere (symlinks)      │
╰────────────────────────────────────────────────────────────────╯
! Antigravity: enforces 1 deny only partly.
! Codex: cannot enforce 1 deny, cannot use 3 commands, keeps its own copy of 4
  items.
! Gemini CLI: enforces 1 deny only partly.
! and 2 more, see promptstor status
! 2 files replaced, 3 rules moved into the managed section.
  Also: edit guards on, PromptStor MCP server added to every agent.
  Everything is backed up first. Undo with one command.

▌ Apply
  Change what is shared
  Review the 2 differences
  Cancel

↑↓ move  enter choose  esc cancel
```

The grid has a column for each agent, with the primary first, and a row for each kind of item you have. The first number in a cell is what the agent has today. `+n` is what it gains, `+n part` what it takes only partly and `✗n` what it cannot take. `─` means there is nothing to show. Rules, skills, commands, subagents and denies are shared, including those that only one agent has. MCP servers, hooks and allows show `n stays`, because they stay with the agent they came from.

On a narrower terminal the grid flips, with agents down the side. When that is still too wide, one line for each agent says what it gains, and a **KEPT** row counts what stays. Plain output uses those lines too. With a single agent there is no grid.

Below the grid:

- **DIFFERS** counts items that share a name but not their content. The primary agent's version replaces the others, including files that PromptStor did not create. When the primary agent does not have the item, the version from the agent with the most items wins. Symlinked copies are never replaced.
- **SKIPPED** counts items in symlinked files. PromptStor does not write through a symlink.

The lines marked `!` are short notes, for example what an agent cannot use, which copies an agent keeps for itself, and how many files are replaced or rules moved. Rules written directly in a tool's rules file are moved into PromptStor's managed section. Import lines and the files they point to stay as they are. Any other original file that a tool already loads and that is not replaced is never deleted, and that tool keeps loading it. A dry run shows the same summary without the menu.

**Change what is shared** opens one tick list for agents and then one for each kind of item.

```
Rules  3 of 4
Ticked items go to every agent. Unticked ones stay where they are.

▌ ◉ General          Claude Code and Codex → all agents
  ◉ Commit style     Claude Code → all agents
  ◉ SQL migrations   Codex → all agents
  ○ Scratch notes    stays in Claude Code only

space tick  a all  / filter  enter done  esc cancel
```

Beside its name, a ticked item shows where it comes from and where it goes. When agents hold different versions, only the one whose version is used is named as the source. With a single agent there is nowhere else to go, so the row reads for example `Codex only`. An agent that keeps its own copy is named after the destination, or the destination reads `all other agents` when that copy is the one being shared. An unticked one shows where it stays, and the text changes as you tick. When a row is too long for the terminal, agent names become a count or are left out, so that where the item goes stays visible. The title counts the ticked items. Space ticks, `a` ticks or clears everything, `/` filters by name and Enter confirms.

**Review the differences** shows the versions of each difference in boxes. Left and right choose which agent's version wins, and Enter moves on.

```
Difference 1 of 2  rule General
╭──────────────────────╮ ╭──────────────────────╮
│ Claude Code  primary │ │ Codex                │
│ Try to be neutral.   │ │ We're equals.        │
╰──────────────────────╯ ╰──────────────────────╯

‹ Use Claude Code's version ›

←→ choose  enter next  esc cancel
```

**Cancel** in the menu also exits with code 130 and writes nothing.

### 3. Apply

PromptStor takes a snapshot, writes the library and syncs every agent. The result looks like this.

```
✓ Your agents now share one setup

├─ ✓ Claude Code  19 rules · 16 skills · 1 deny   PRIMARY
├─ ✓ Codex        19 rules · 16 skills · 1 deny
├─ ✓ Gemini CLI   via ~/.gemini/promptstor.md
├─ ✓ opencode     via ~/.config/opencode/promptstor.md
└─ ! Antigravity  15 of 19 rules, 16 skills and 1 deny · relies on Gemini CLI's
                  memory file, which is behind a symlink and cannot be written

 TRY IT   ask Gemini CLI about your "General" rules
  UNDO    promptstor restore 20261129T034149Z-2a0c
 DETAILS  promptstor status

Needs you, run promptstor doctor
● ~/.codex/config.toml is blocked (shared file conflict: two owners)
● Claude Code: Reviews in ~/.claude/CLAUDE.md: PromptStor's part of this file
  is still there

Note: Codex skips changed hooks until you trust them again in /hooks.
```

An agent that did not receive everything is marked with `!` and shows what it got and why. Anything that still needs you is listed at the end.

### Options

- `--primary <agent>` and `--tools <agents>` answer the choice of agents in advance. Every installed agent is synced unless you pass `--tools`.
- `--project <dir>` includes a repository.
- `--yes` takes the agent with the most items as primary, prints the summary and applies it. Without a terminal, doctor needs `--yes`.
- `--details` also prints the table of detected tools, how the tools differ and every file written. Together with `--dry-run` it prints a preview of every change. With `--details` the questions stay styled, but the summary and the result are plain text.
- `--json` together with `--yes` or `--dry-run` prints one JSON document with the tools, the differences, the planned and blocked files and the unsupported items. `summary` holds the counts of `shared` and `kept` items by kind, plus `different` and `left_alone`. `denies` lists each shared deny with `acknowledged`, the agents it is acknowledged for. `snapshot` is the id to pass to `promptstor restore` to undo the run (empty on a dry run).

### Rules files that are managed elsewhere

When the rules file of Claude Code, Gemini CLI or opencode is a symlink or listed as external, PromptStor does not touch it. It writes the shared rules to a `promptstor.md` file that it owns.

| Agent | File PromptStor writes | How the agent finds it |
|-------|------------------------|------------------------|
| Claude Code | `~/.claude/rules/promptstor.md` | Claude Code loads every file in that folder |
| Gemini CLI | `~/.gemini/promptstor.md` | Listed under `context.fileName` in `~/.gemini/settings.json` |
| opencode | `~/.config/opencode/promptstor.md` | Listed under `instructions` in `opencode.jsonc` |

When PromptStor cannot write one of these, for example because the settings file is a symlink too, the agent gets no shared rules and the reason names what to change. A skills folder that is itself a symlink is not written either.

If PromptStor's section is still in the rules file (for example after you moved that file into a dotfiles repository), the side file waits until you remove the section there and run `promptstor sync`.

## Checking for drift

After the first run, `promptstor doctor` compares every agent with the library. Run it whenever you want to know whether they still match.

```sh
promptstor doctor
```

Exit code 0 means everything is in sync when the run ends, 1 means something still needs you, 2 is an error, 130 is a cancel with Ctrl+C or Esc. Code 0 means that `promptstor doctor --check` run right afterwards would report no drift, so **Cancel** in a menu and `--dry-run` exit 1 while there is drift. A run that cannot check the result after writing also exits 1.

With `--json`, stdout is one JSON document and other messages go to stderr.

When nothing has drifted, the answer is **IN SYNC**. Otherwise it is **DRIFT**, with a row for each thing that happened since the last check.

```
 PromptStor  5 agents · library 0de2a87 · checked just now

  DRIFT    Since the last check
╭─────────────────────────────────────────────────────────────────────────────╮
│  DECIDE    commit-style edited by hand in Claude Code                       │
│  DECIDE    no-curl-pipe: new deny, Codex needs your OK                      │
│   SYNC     2 files out of date · Codex · 1 file blocked by an open decision │
│   KNOWN    4 limits                                                         │
╰─────────────────────────────────────────────────────────────────────────────╯

Known limits (these stay until your setup changes)
  ! Antigravity  can't use 19 rules      Gemini CLI's memory file is a symlink
  ! Antigravity  enforces 1 deny partly  not enforced in the Antigravity App
                                         and IDE
  ! Codex        can't use 3 commands    Codex has no custom commands
  · opencode     4 MCP servers           managed in
                                         ~/.config/opencode/opencode.json

▌ Decide the 2 things
  Sync the 2 files now, decide later
  Show what would change
  Cancel

↑↓ move  enter choose  esc cancel
```

- **DECIDE** is something only you can answer, such as a hand edit or a new deny.
- **SYNC** counts the files that a sync would write.
- **FIX BY HAND** is drift that PromptStor cannot repair. The row says what is in the way. When this is all there is, there is no menu.
- **KNOWN** counts the limits listed below the table. They are what an agent cannot use, or what is managed elsewhere, grouped by cause. They are shown on every run and are not drift by themselves.

Nothing is written until you choose to sync or save. When your answers leave no file to write, the menu offers to save them. Ctrl+C or Esc cancels with exit code 130.

### Decide

**Decide** shows one screen for each open question. A hand edit appears next to the library version.

```
1 of 2  commit-style was edited by hand
        in ~/.claude/CLAUDE.md, Claude Code
╭──────────────────────────────╮ ╭──────────────────────────────╮
│ library                      │ │ your edit                    │
│ Write subject in imperative. │ │ Write subject in imperative. │
│ Keep it under 50 chars.      │ │ Keep it under 72 chars.      │
╰──────────────────────────────╯ ╰──────────────────────────────╯

▌ Decide later (this file is not synced until then)
  Keep my edit, every agent gets it
  Put the library version back

↑↓ move  enter choose  esc cancel
```

The choices say who gets your edit. Other questions, such as a new deny, are answered with Yes or No. PromptStor then returns to the report, which shows what you chose.

### Sync

Before it writes, PromptStor lists the files and what each one gets. The screen below follows **Decide**, after you chose to put the library version back, so the Claude Code file is now part of the sync.

```
Ready to sync 3 files · backed up first · undo with one command
╭─────────────┬──────────────────────┬────────────────────╮
│ Claude Code │ ~/.claude/CLAUDE.md  │ 1 rule updated     │
│ Codex       │ ~/.codex/AGENTS.md   │ 1 rule updated     │
│ Codex       │ ~/.codex/config.toml │ 1 MCP server added │
╰─────────────┴──────────────────────┴────────────────────╯

▌ Sync
  Show the diffs
  Cancel

↑↓ move  enter choose  esc cancel
```

**Show the diffs** prints every change and comes back to this menu. **Cancel** goes back to the report and keeps your answers.

After writing, PromptStor says what it did and how to undo it.

```
✓ Synced 3 files. Every agent matches the library again.
    UNDO    promptstor restore 20261130T154200Z-1a2b
```

The second sentence appears only when a new check finds no drift. Notes follow when they apply, for example that Codex hooks need your trust again. **Sync the N files now, decide later** writes everything else and leaves a file with an undecided hand edit exactly as it is, so that run exits 1.

With `--yes` there are no menus and each question gets its default answer. A deny is not acknowledged and a runtime grant is not added. A copy that PromptStor made and that overrides another version is removed. While a hand edit is unresolved, nothing is written. Otherwise PromptStor prints the list of files and syncs them. When there is nothing to write, it says why instead. `--dry-run` shows the report and writes nothing.

## Day to day

Edit items in `~/.config/promptstor/library/` (see [library format](docs/library-format.md)), then sync. A file you add by hand gets its id on the next sync.

| Command | What it does |
|---------|--------------|
| `promptstor sync --dry-run` | Print the changes without writing them |
| `promptstor sync` | Write the library into every selected tool |
| `promptstor sync --project <dir>` | Also sync a repository |
| `promptstor doctor` | Report drift and ask how to resolve it |
| `promptstor doctor --check` | Report drift without asking. Exit code 0 is clean, 1 is drift, 2 is an error. Add `--json` for JSON. |
| `promptstor external list` | Show the files another tool or script writes. Also `external add <path>` and `external remove <path>`. |
| `promptstor status` | Show the last check, the library hash, the selected tools and what each file needs (see below) |
| `promptstor check --ci` | In a repository, compare the committed files with `.promptstor/` (see [CI check](docs/ci.md)) |
| `promptstor restore --list` | List snapshots, newest first |
| `promptstor restore <snapshot>` | Put files back the way a snapshot recorded them |
| `promptstor schedule install` | Check for drift every hour and notify on changes. Also `schedule status` and `schedule remove`. |
| `promptstor mcp` | Serve the library to agents over MCP on standard input and output |
| `promptstor adapters` | List the supported tools (see [adapter reference](docs/adapters.md)) |
| `promptstor version` | Print the version |

The first run registers the MCP server in your tools, so an agent can list, search, read, change and remove items and ask for the drift report. A change to the personal layer is synced at once. A change to a project becomes a git branch for you to review.

`promptstor status` also lists, under `agents and files`:

- files that are blocked for a reason other than a symlink or the external list
- copies that an agent keeps for itself instead of the library version
- items that an agent cannot use or enforce, with the reason
- files replaced on the first run, with the snapshot that holds the original

### Drift that needs you

`promptstor doctor --check` and the scheduled check report these among other kinds.

| Kind | Meaning | Fix |
|------|---------|-----|
| `edited-by-hand` | A part that PromptStor manages was changed by hand | Run `promptstor doctor` and choose to keep the edit or to overwrite it |
| `unenforced-deny` | A deny or an edit guard belongs in a symlinked or external file, so it is not in effect | Let PromptStor write the file (`promptstor sync --replace-symlink <path>` for a symlinked file, `promptstor external remove <path>` for an external one), or leave that agent out of the deny's targets in the library |
| `left-behind` | PromptStor's earlier text or setting is still in a file that is now symlinked or external | Remove it where the file is managed, then run `promptstor sync` |

## Backups and restore

PromptStor takes a snapshot on the first run and again before every change. If a snapshot fails, nothing is written.

```sh
promptstor restore --list
promptstor restore <snapshot> --dry-run
promptstor restore <snapshot>
```

- The first run prints its snapshot id. Restoring it puts your tool files back as they were. Your library and PromptStor settings stay.
- A restore makes folders match the snapshot, so files added to a backed up folder afterwards are removed. Run it with `--dry-run` first.
- A folder that did not exist when the snapshot was taken is removed again when every file in it was written by PromptStor. When it also holds files PromptStor did not write, the restore leaves the folder alone and lists those files.
- Every restore takes a snapshot of its own and prints how to undo it.
- `--tool <id>` restores the files of one tool only.
- After a sync or a restore, PromptStor keeps the newest 100 snapshots of changes and restores and deletes older ones. First run snapshots are always kept.

Snapshots keep your configuration files whole, including secrets already in them. Credential files are never copied. See [privacy](docs/privacy.md) for the list and for where data is kept.

## Good to know

- **Gemini CLI** rewrites its `settings.json` on every start and replaces a symlinked `settings.json` with a regular file.
- **Codex** rewrites every MCP server table in `config.toml` when you run `codex mcp add`. It follows symlinks when it writes.
- **Codex** skips a changed hook until you trust it again in `/hooks`.
- **Antigravity**'s importer copies other tools' MCP servers into `~/.gemini/config/plugins`, including secrets in plain text.
- **Antigravity** gets no edit guard in this release, because its hook must decide every call.
- **opencode** lets the last matching rule win, so a later rule of your own can allow what PromptStor denies. Creating `~/.config/opencode/AGENTS.md` also stops opencode from reading `~/.claude/CLAUDE.md` as a fallback.
- **opencode** reads `opencode.json` and then `opencode.jsonc` and lets the later file win. PromptStor writes `opencode.jsonc` only, so it never copies a server that `opencode.json` (or a `.opencode` config in a project) already defines. An equal server is reported as `provided by` that file and is not drift. A different one is reported as a conflict naming the file, and you decide which version stays. Claude Code project servers that also exist in the local scope of `~/.claude.json` are treated the same way.
- **Cursor** support is built from its documentation only and has not yet been checked against a real install.
- A deny that a tool cannot fully enforce needs your acknowledgement. On the first run, applying acknowledges it for the agents that the summary names. Later, `promptstor doctor` asks. In a repository, commit `.promptstor/acks.json` to acknowledge it for the team (see [CI check](docs/ci.md)).
- MCP servers and hooks belong to the tool they were found in. The first run targets each one at its source tools only, unless you tick it under **Change what is shared**. When tools hold different versions of a same named server, each version stays with its own tool, and only one of them can be shared. Settings PromptStor cannot represent, such as Claude Code's `headersHelper` or Codex's `startup_timeout_sec`, stay with the server and are written back to that tool unchanged. A tool that needs such a setting and cannot express it reports the server as unsupported.
- A deny that several tools hold is stored once. Allow rules in a tool's main settings file are your own configuration. Only approvals a tool writes for itself, such as Claude Code's `.claude/settings.local.json` and Codex's `rules/default.rules`, are reported as runtime grants.
- Personal and device items are never written into project files.
- A hand edit inside a part of a file that PromptStor manages is never overwritten silently. `promptstor sync` blocks the whole file with `edited by hand`, writes nothing in it and exits 1, and `promptstor doctor --check` and the scheduled check report it as `edited-by-hand`. `promptstor doctor` asks for each such part whether to keep the hand edit (it is pulled into the library) or overwrite it with the library. With `--yes` the block stays. PromptStor warns about secrets it recognises, such as `NAME=value` assignments, `Bearer` tokens and secret named flags or headers, but not every token in plain prose. A hand edit that holds one is never kept in a project library, and at user scope it stays with the tool it came from.
- Symlinked configuration is reported and left alone. `promptstor sync --replace-symlink <path>` replaces a symlinked file with a regular one and takes it over.
- `promptstor sync` skips symlinked files and files you marked as external without failing. It prints one line per reason with a count, and `--verbose` lists every skipped file. A skipped file that would carry a deny or an edit guard still fails, because the protection would not be in effect, and `promptstor doctor --check` reports it as `unenforced-deny`. Any other block, such as a conflict, a file PromptStor did not create or an unacknowledged deny, is printed in full and makes `sync` exit 1. `promptstor check --ci` compares a symlink whose target stays inside the repository through that target, and fails on one that leaves it, because CI cannot see the target (see [CI check](docs/ci.md)).
- Some files are written by another tool or script, such as a dotfiles setup that generates `~/.codex/AGENTS.md`. List them with `promptstor external add <path>` after the first run. The list applies from the second run on, because the first run has no configuration to read it from. PromptStor never adopts, writes or deletes those files and reports them as `external` in every drift report. `promptstor external list` and `promptstor external remove <path>` show and shrink that list. A directory covers every file inside it.

## Release 1 limits

- Windows is best effort. It is not tested in CI, scheduled checks are not available there, and the GitHub Action supports Linux and macOS only.
- There is no sync between machines yet, and no accounts or teams.
- The macOS binaries are not signed or notarized. macOS can refuse to run one that you downloaded with a browser. The `curl` commands under Install avoid that.

## Development

The `devbox` form runs Go in a container. It is what the maintainer uses.

```sh
devbox run tools go test ./...
devbox run tools go vet ./...
devbox run tools go build ./cmd/promptstor
```

With Go 1.27 installed, run the same commands without `devbox run tools`. Regenerate the adapter reference after changing an adapter:

```sh
go run ./cmd/promptstor adapters --markdown > docs/adapters.md
```

In a devbox, redirect inside the container so that build output stays out of the file:

```sh
devbox run tools sh -c 'go run ./cmd/promptstor adapters --markdown > docs/adapters.md'
```

Contribution rules are in [AGENTS.md](AGENTS.md).

## Licence

MIT. See [LICENSE](LICENSE).
