<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/lockup-dark.png">
    <img src="assets/lockup-light.png" alt="ccshift" width="320">
  </picture>
</p>

<h1 align="center">A session manager for Claude Code</h1>

<p align="center">
  <a href="https://github.com/timileyinpelumi/ccshift/actions/workflows/ci.yml"><img src="https://github.com/timileyinpelumi/ccshift/actions/workflows/ci.yml/badge.svg" alt="ci"></a>
  <a href="https://github.com/timileyinpelumi/ccshift/releases/latest"><img src="https://img.shields.io/github/v/release/timileyinpelumi/ccshift" alt="release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/timileyinpelumi/ccshift" alt="licence"></a>
</p>

<p align="center"><a href="https://www.timileyin.dev/ccshift">Website</a> · <a href="#install">Install</a> · <a href="#usage">Usage</a> · <a href="#commands">Commands</a> · <a href="#configuration">Configuration</a></p>

ccshift is for people who keep several Claude Code sessions open at once. It saves them as you work and reopens every tab, in order, after a reboot.

- Restore every session with one command, each in its own tab
- Find a past session by what was said in it, and resume it
- Name sessions and their tabs after the repository and branch
- Hand a session that is running out of context over to a fresh one
- Let your agents look up your other sessions, over MCP

It works in tmux, kitty, WezTerm, zellij, iTerm2, Windows Terminal and [others](#terminals), and restores Codex CLI and Gemini CLI sessions too.

<p align="center">
  <img src="assets/demo.gif" alt="Three sessions are listed, their tabs close, and ccshift restore opens them again. ccshift find then searches past sessions, and the picker switches to one." width="820">
</p>

## Install

**macOS and Linux**

```sh
curl -fsSL https://www.timileyin.dev/ccshift/install.sh | sh
```

**Windows** (PowerShell)

```powershell
irm https://www.timileyin.dev/ccshift/install.ps1 | iex
```

**Debian and Ubuntu** (apt, with updates through `apt upgrade`)

```sh
sudo install -d -m 0755 /etc/apt/keyrings
curl -fsSL https://timileyinpelumi.github.io/ccshift/apt/ccshift.gpg | sudo tee /etc/apt/keyrings/ccshift.gpg >/dev/null
echo "deb [signed-by=/etc/apt/keyrings/ccshift.gpg] https://timileyinpelumi.github.io/ccshift/apt stable main" | sudo tee /etc/apt/sources.list.d/ccshift.list
sudo apt update && sudo apt install ccshift
```

**Fedora and RHEL**

```sh
sudo dnf install https://github.com/timileyinpelumi/ccshift/releases/latest/download/ccshift_amd64.rpm
```

**With Go** (1.25 or newer)

```sh
go install github.com/timileyinpelumi/ccshift/cmd/ccshift@latest
```

On arm64, use the `arm64` packages. The install scripts verify the published checksum and install to `~/.local/bin`, or `%LOCALAPPDATA%\Programs\ccshift` on Windows. `CCSHIFT_INSTALL_DIR` changes the location and `CCSHIFT_VERSION` pins a release.

Requires [Claude Code](https://claude.com/claude-code).

## Quick start

```sh
ccshift init      # add the hooks and statusline to Claude Code
ccshift doctor    # check the setup
```

Restart any sessions that were already open. From then on your layout is saved as you work. After a reboot:

```sh
ccshift restore
```

## Usage

### Restore and save

```sh
ccshift restore              # every workspace
ccshift restore work         # one workspace
ccshift restore work --pick  # choose an older save
ccshift restore --dry-run    # show what would open
```

Sessions that are already running are skipped. The layout is saved when a session starts and after each turn:

- A session you exit (`/exit`, Ctrl+D, Ctrl+C) leaves the save.
- A session that was killed, or whose terminal was closed, stays and comes back on the next restore.
- `ccshift forget <name>` removes a session. One that has not run for 14 days is dropped.

`ccshift save` saves on demand, and `ccshift save --edit` lets you reorder the sessions first.

### Search and switch

```sh
ccshift find refund webhook      # past sessions that mention both words, newest first
ccshift find refund --here       # only sessions from this directory
ccshift find refund --resume 1   # resume the first match
```

`ccshift` on its own opens a picker over running and saved sessions. Type to filter, Enter to switch or resume, Ctrl+X to hand off.

### Names

| Situation | Name |
|---|---|
| Branch contains a ticket id | `api · PAY-2193` |
| Any other branch | `web · checkout-v2` |
| Default branch, once Claude has titled the session | `docs · Install guide` |
| Two sessions with the same name | `api · PAY-2193 #2` |

The name follows the branch. One you set yourself, with `/rename` in Claude or `ccshift rename`, always wins.

```sh
ccshift new login fix           # start Claude in this tab with a name
ccshift rename 3 login fix      # rename session 3 from ccshift ls
ccshift rename 3 --reset        # back to the generated name
ccshift rename --edit           # edit every name in your editor
```

Claude shows the new name the next time the session is resumed.

### Context and handoff

`ccshift ls` shows how full each session's context is, as Claude Code reports it. You get a desktop notification at 70% and again at 85%.

<p align="center">
  <img src="assets/handoff.gif" alt="ccshift ls shows a session at 87%. ccshift handoff writes a brief and opens a new session next to it that reads the brief." width="820">
</p>

```sh
ccshift handoff api              # hand off the session named "api"
ccshift handoff api --edit       # edit the brief first
ccshift handoff api --close-old  # close the old tab afterwards
ccshift handoff api --no-launch  # only write the brief
```

Inside Claude, `!ccshift handoff` hands off the session you are in.

A fresh Claude writes the brief from the session's transcript: goal, decisions, what is done, current state, next steps, open questions and gotchas. The new session reads it, runs on the same model, and takes the old one's place in the saved layout. With `auto_handoff = true` this happens by itself at the last warning.

Your own statusline keeps working: ccshift runs it and shows its output. In a project that sets a statusline of its own, `ls` shows the tokens in use, such as `340k`, in place of a percentage.

### MCP server

Let your agents see your other sessions:

```sh
claude mcp add --scope user ccshift -- ccshift mcp
```

Then ask "is another session already working on this?" or "how did we fix the double refunds?".

| Tool | What it does |
|---|---|
| `list_sessions` | Running sessions, with branch, status and context used |
| `search_sessions` | Past sessions whose messages contain the given words |
| `read_session` | What was asked, answered and changed in one session |
| `hand_off` | Continue the calling session in a new tab. Added by `--allow-handoff` |

An agent sees the sessions of the project it runs in. Tool output is left out, and credentials are replaced with `[redacted]`. [docs/mcp.md](docs/mcp.md) covers sharing more directories and other clients.

### Codex CLI and Gemini CLI

If `~/.codex` or `~/.gemini` exists, `ccshift init` adds its hooks there too. Those sessions are listed, saved and restored with the rest. Names, context and handoff are for Claude Code sessions.

### Workspaces

Each workspace is saved on its own and restored into its own window.

```toml
[workspaces]
work = ["~/dev/work"]
personal = ["~/dev/personal"]
```

Everything else goes into `default`.

## Commands

| Command | What it does |
|---|---|
| `ccshift` | Open the picker |
| `ccshift find <words> [--here] [--resume N]` | Search past sessions and resume one |
| `ccshift ls [--all] [--json]` | List running sessions in tab order, with status and context used |
| `ccshift save [workspace] [--edit] [--force]` | Save the layout now |
| `ccshift restore [workspace] [--pick] [--dry-run]` | Reopen saved sessions |
| `ccshift new [name] [-- claude args]` | Start a named session in this tab |
| `ccshift rename <target> <name>` | Name a session. Also `--reset` and `--edit` |
| `ccshift focus <target>` | Switch to a session's tab |
| `ccshift handoff [target]` | Continue a session in a fresh one |
| `ccshift forget <name>` | Remove a session from the save |
| `ccshift ws` | List workspaces |
| `ccshift mcp [dir ...] [--allow-handoff]` | Serve sessions to a coding agent over MCP |
| `ccshift init [--remove]` | Add or remove the hooks and statusline |
| `ccshift update [--check]` | Install the latest version |
| `ccshift uninstall [--keep-data]` | Remove ccshift and everything it added |
| `ccshift doctor` | Check the setup |
| `ccshift feedback` | Open the feedback form |
| `ccshift version` | Print the version |

A `<target>` is a number, a three letter code or a name from `ccshift ls`, the start of a name or session id, or `.` for the session you are in. Most commands take `--terminal <name>` to override detection.

## Terminals

| Terminal | System | Restore opens | Tab order | Titles and focus |
|---|---|---|---|---|
| tmux, kitty, WezTerm, zellij 0.44+ | Linux, macOS | tabs | read from the terminal | yes |
| Konsole | Linux | tabs | read from the terminal | yes |
| iTerm2 | macOS | tabs | read from the terminal | yes |
| Terminal | macOS | windows | read from the terminal | yes |
| WezTerm | Windows | tabs | read from the terminal | yes |
| Windows Terminal | Windows | tabs | kept from the last restore | no |
| GNOME Terminal, Ptyxis, Tilix, Xfce Terminal | Linux | tabs | kept from the last restore | no |
| Alacritty, foot, Ghostty | Linux, macOS | windows | kept from the last restore | no |

Where a terminal does not report its tab order, `ccshift save --edit` sets it by hand.

- **kitty** needs remote control, in `kitty.conf`:
  ```
  allow_remote_control socket-only
  listen_on unix:/tmp/kitty-{kitty_pid}
  ```
- **Konsole** needs `qdbus`.
- **WSL** runs the Linux version.

Linux support is stable. macOS and Windows are in beta.

## Configuration

`~/.config/ccshift/config.toml`, or `%AppData%\ccshift\config.toml` on Windows. Every setting is optional.

```toml
warn_thresholds = [70, 85]        # context percentages that notify
autosave_debounce_seconds = 30    # at most one autosave per this many seconds
stale_days = 14                   # drop a saved session that has not run for this long
history_keep = 20                 # manual saves kept per workspace
sync_tab_titles = true            # keep tab titles in step with session names
brief_model = "sonnet"            # model that writes handoff briefs
support_note = true               # an occasional line asking for support
auto_update = true                # install new releases automatically
auto_handoff = false              # hand off by itself at the last warning threshold
telemetry = true                  # send anonymous usage data
ticket_pattern = "\\b([A-Z][A-Z0-9]{1,5})[-_](\\d{2,})\\b"   # prefix and number of a ticket id
ticket_ignore = ["fix", "node", "react"]                     # prefixes that are not tickets

[workspaces]
work = ["~/dev/work"]
```

## Update and uninstall

ccshift checks for a new release once a day and installs it. With `auto_update = false`, run `ccshift update` yourself. An apt install updates with `sudo apt upgrade`, and an `.rpm` by installing the new package.

```sh
ccshift uninstall              # hooks, saved data, settings and the program
ccshift uninstall --keep-data  # keep saved layouts, names and settings
```

After `ccshift uninstall`, remove a packaged install with `sudo apt remove ccshift` or `sudo dnf remove ccshift`.

## Development

```sh
go test ./...
go build -o ccshift ./cmd/ccshift
scripts/e2e.sh ./ccshift    # end to end, in a real tmux
```

[docs/design.md](docs/design.md) explains how ccshift works. Bugs and ideas go to [GitHub issues](https://github.com/timileyinpelumi/ccshift/issues) or `ccshift feedback`.

## Telemetry

ccshift collects anonymous telemetry.

## Support

If ccshift saves you time, star the repository or [support its development](https://paystack.shop/pay/ne1sknbf3o).

## Licence

[MIT](LICENSE). Third party licences are in [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES). ccshift is an independent project, not affiliated with Anthropic.
