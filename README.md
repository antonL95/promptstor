# PromptStor

PromptStor is an open source command line tool that keeps the instructions of your coding agents in one library. It works with Claude Code, Codex, Gemini CLI, Antigravity, opencode and Cursor. It covers rules, skills, commands, subagents, permissions, hooks and MCP servers.

It imports what each installed tool already has, writes the library back in each tool's own format, backs up files before it changes them, and reports drift when a file no longer matches. It owns only the parts it wrote. Everything else in your configuration files stays as it is.

## Install

Download the archive for your system and `checksums.txt` from [GitHub releases](https://github.com/antonL95/promptstor/releases). There are builds for macOS and Linux (amd64 and arm64) and for Windows (amd64, as a zip). There is no Homebrew package in release 1.

```sh
version=1.0.0
archive="promptstor_${version}_darwin_arm64.tar.gz"
base="https://github.com/antonL95/promptstor/releases/download/v${version}"
curl -fLO "$base/$archive"
curl -fLO "$base/checksums.txt"
shasum -a 256 --ignore-missing -c checksums.txt
tar -xzf "$archive" promptstor
```

On Linux, use `sha256sum` in place of `shasum -a 256`. Continue only if the check prints `OK`.

Move `promptstor` to a permanent folder on your `PATH` before the first run. Edit guards, the MCP server entry and scheduled checks record where the binary is.

## First run

Start with a dry run. It asks the same questions and shows what would change, and it writes nothing.

```sh
promptstor doctor --dry-run
```

When the preview looks right, run it for real.

```sh
promptstor doctor
```

The first run finds your installed tools and asks which one is primary (its version wins when tools disagree). Every installed tool is kept in sync unless you pass `--tools`. Rules, skills, commands and denies are shared with every tool; MCP servers, hooks and allows stay with the tool they came from. An original file a tool already loads is never deleted, and that tool keeps loading it. It takes a snapshot before it changes anything, shows a preview and asks before applying it. Add `--project <dir>` to include a repository.

## Day to day

Edit items in `~/.config/promptstor/library/` (see [library format](docs/library-format.md)), then sync. A file you add by hand gets its id on the next sync.

| Command | What it does |
|---------|--------------|
| `promptstor sync --dry-run` | Print the changes without writing them |
| `promptstor sync` | Write the library into every selected tool |
| `promptstor sync --project <dir>` | Also sync a repository |
| `promptstor doctor` | Report drift and ask how to resolve it. On the first run, `--json` together with `--yes` or `--dry-run` prints the setup plan as one JSON document. |
| `promptstor doctor --check` | Report drift without asking. Exit code 0 is clean, 1 is drift, 2 is an error. Add `--json` for JSON. |
| `promptstor external list` | Show the files another tool or script writes. Also `external add <path>` and `external remove <path>`. |
| `promptstor status` | Show the last check, the library hash and the selected tools |
| `promptstor check --ci` | In a repository, compare the committed files with `.promptstor/` (see [CI check](docs/ci.md)) |
| `promptstor restore --list` | List snapshots, newest first |
| `promptstor restore <snapshot>` | Put files back the way a snapshot recorded them |
| `promptstor schedule install` | Check for drift every hour and notify on changes. Also `schedule status` and `schedule remove`. |
| `promptstor mcp` | Serve the library to agents over MCP on standard input and output |
| `promptstor adapters` | List the supported tools (see [adapter reference](docs/adapters.md)) |
| `promptstor version` | Print the version |

The first run offers to register the MCP server in your tools, so an agent can list, search, read, change and remove items and ask for the drift report. A change to the personal layer is synced at once. A change to a project becomes a git branch for you to review.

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
- A deny that a tool cannot fully enforce waits for your acknowledgement, which `promptstor doctor` asks for. In a repository, commit `.promptstor/acks.json` to acknowledge it for the team (see [CI check](docs/ci.md)).
- MCP servers and hooks belong to the tool they were found in. On the first run, `promptstor doctor` imports them from every selected tool and targets each one at its source tools only. A server or hook that some tools lack is shared with them only when you say yes. When tools hold different versions of a same named server, each version stays with its own tool, and doctor asks which version to share. Settings PromptStor cannot represent, such as Claude Code's `headersHelper` or Codex's `startup_timeout_sec`, stay with the server and are written back to that tool unchanged. A tool that needs such a setting and cannot express it reports the server as unsupported.
- A rule that only one tool has, such as a section of one tool's user rules file, is not shared on its own. Doctor asks for each one whether to share it with all selected tools, keep it only in that tool, or skip it. With `--yes` it stays only in the tool it came from.
- A deny that several tools hold is stored once and targeted at those tools. Doctor asks whether to share a deny with the selected tools that lack it, and the default answer is yes. Allow rules in a tool's main settings file are your own configuration. Only approvals a tool writes for itself, such as Claude Code's `.claude/settings.local.json` and Codex's `rules/default.rules`, are reported as runtime grants.
- Personal and device items are never written into project files.
- A hand edit inside a part of a file that PromptStor manages is never overwritten silently. `promptstor sync` blocks the whole file with `edited by hand`, writes nothing in it and exits 1, and `promptstor doctor --check` and the scheduled check report it as `edited-by-hand`. `promptstor doctor` asks for each such part whether to keep the hand edit (it is pulled into the library) or overwrite it with the library. With `--yes` the block stays. PromptStor warns about secrets it recognises, such as `NAME=value` assignments, `Bearer` tokens and secret named flags or headers, but not every token in plain prose. A hand edit that holds one is never kept in a project library, and at user scope it stays with the tool it came from.
- Symlinked configuration is reported and left alone. `promptstor sync --replace-symlink <path>` replaces a symlinked file with a regular one and takes it over.
- When the rules file of Claude Code, Gemini CLI or opencode is a symlink or listed as external, the shared rules go to a `promptstor.md` file that PromptStor owns, and the agent is pointed at it. If PromptStor's section is still in that rules file (for example after the file was moved into a dotfiles repository), the side file is not written until you remove the section there, and `promptstor doctor --check` reports it as `left-behind`.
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
