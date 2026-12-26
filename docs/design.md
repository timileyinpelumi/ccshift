# How ccshift works

ccshift is one Go binary with no daemon. Claude Code calls it through hooks and a statusline command, and you call it from a terminal. Start-up time matters because the hooks run after every turn.

## Packages

| Package | What it does |
|---|---|
| `cli` | One file per command, and the hooks |
| `claude` | Reads sessions, transcripts, hook input and statusline input. The only package that knows Claude Code's formats |
| `term` | One adapter per terminal |
| `layout` | Tab order, and the rules for merging a running layout into a saved one |
| `store` | State on disk, and its lock |
| `names`, `target` | Generated names, and finding a session from what the user typed |
| `handoff` | The extract a brief is written from |
| `redact` | Removes credentials from what the MCP server returns |
| `settings` | Edits `settings.json` without reordering it |
| `proc` | Process information on Linux, macOS and Windows |
| `config`, `telemetry`, `ui`, `update` | What their names say |

## Rules the code keeps

- A hook never breaks a session. Hooks exit 0, stop after two seconds and log errors to a file.
- A crash, a shutdown or a closed terminal never removes a session from a save.
- `restore` never opens a session that is already running.
- ccshift never writes to Claude Code's session files. It passes flags such as `--name`, and `init` edits `settings.json` after making a backup.

## Sessions and tabs

Running sessions come from `claude agents --json`, or from `~/.claude/sessions` when that fails.

To match a session to its tab, the `SessionStart` hook records the variables its terminal set, such as `TMUX_PANE` or `KITTY_WINDOW_ID`. Sessions older than the hooks are matched by reading their process environment. Terminal.app sets no variable per tab, so there it is the tty.

Adapters come in three tiers:

- **Exact:** reads tabs in their order, sets titles and focuses them. tmux, kitty, WezTerm, zellij, Konsole, iTerm2, Terminal.app.
- **Launch only:** opens tabs. Windows Terminal, GNOME Terminal, Ptyxis, Tilix, Xfce Terminal.
- **Windows only:** opens windows. Alacritty, foot, Ghostty.

For the last two, ccshift keeps the order it last restored, followed by newer sessions in the order they started. `save --edit` changes it.

Sessions are launched with Claude Code's own per-session variables cleared. A tmux server started from inside a session passes them to every new tab, and a session that inherits them saves no transcript.

## Autosave

The `SessionStart` and `Stop` hooks save the layout, at most once every 30 seconds after a turn. Running sessions are written in tab order. Saved sessions that are not running keep their place.

`SessionEnd` removes a session when you ended it: `/exit`, Ctrl+D, Ctrl+C, `/clear` or `/resume`. A killed process or a closed terminal reports a different reason, and the session stays.

## Names

A name is worked out each time it is shown. The first that applies wins:

1. One set with `ccshift rename`.
2. One set in Claude with `/rename` or `-n`.
3. `<repo> · <TICKET>`, when the branch has a ticket id.
4. `<repo> · <branch>`, on any branch but the default one.
5. `<repo> · <title>`, once Claude has titled the session.
6. `<repo>`.

A linked worktree uses the main repository's name. Sessions with the same name get `#2`, `#3`, and keep their number when others close.

## Context

`ccshift statusline` records the percentage and window size that Claude Code passes to it, then runs your own statusline command with the same input.

When it has not reported for ten minutes, the `Stop` hook reads the tokens in use from the transcript. They become a percentage only when the statusline has given the size of the window. Otherwise `ls` shows the tokens, and there is no warning. A compaction clears the reading.

Each threshold in `warn_thresholds` notifies once, and again only after usage has dropped 10 points below it.

## Handoff

1. **Extract.** User messages, replies, the names of tools and files used, the todo list and the state of the repository are taken from the transcript. Tool results and thinking are not. The last 10 turns are complete, older ones keep the request and the final reply, cut to 500 bytes each. The whole is at most 150,000 bytes.
2. **Brief.** `claude -p` writes it with `brief_model`. It can read the repository and cannot change it.
3. **Launch.** A new session starts with the brief's path as its first message, on the old session's model. tmux and kitty open it next to the old tab, other terminals at the end.
4. **Record.** The new session takes the old one's place in every save.

If the brief fails, the extract is kept and the command to continue from it is printed. If no tab can be opened, the save is left alone and the command to run is printed.

Through the MCP server the agent writes the brief itself, because it already has the conversation. That works once per session, and a call the client has given up on still finishes, so a retry cannot open a second tab.

## MCP server

The server runs over stdio, because it reads local files and finds the calling session among its own parent processes.

Directories decide what it shows. A session belongs to the directory it was started in, and one outside the shared directories gets the same answer as one that does not exist.

Credentials are removed as the transcript is read, before anything is shortened: half of a private key no longer matches the pattern for one. Search runs on the filtered text. It reads every transcript in the shared directories and keeps no index.

[mcp.md](mcp.md) describes the tools.

## State

In `$XDG_STATE_HOME/ccshift` (`~/.local/state/ccshift`), or `%LocalAppData%\ccshift\state` on Windows:

```
workspaces/<name>/latest.json     the save that restore opens
workspaces/<name>/history/        older saves
names.json                        session names
order.json                        last restored order
context.json                      context readings
session-env.json                  the terminal each session is in
lineage.json                      which session continued which
handoffs/                         briefs, kept for 30 days
ccshift.log
```

Files are written to a temporary name and renamed into place, under a lock.

## Tests

`go test ./...` runs the unit tests. Terminal adapters are tested against recorded output, and tmux against a real server as well. `scripts/e2e.sh` runs save, restore, focus and an MCP handoff in a real tmux. CI runs the tests on Linux, macOS and Windows, and the end to end run on Linux and macOS.
