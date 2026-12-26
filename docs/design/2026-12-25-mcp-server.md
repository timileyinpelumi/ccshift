# MCP server design

Date: 2026-12-25, revised 2026-12-26 after a review
Status: draft, awaiting review

## What it is

`ccshift mcp` is an MCP server that gives a coding agent four tools over ccshift's data: list running sessions, search past ones, read one, and (when allowed) hand the calling session off to a fresh one.

Two problems it solves. Someone with five sessions open is the only one who knows what each is doing, and has to stop two of them editing the same files. And a new session knows nothing of what an old one decided, so it asks again or decides differently.

Session search over MCP exists already: ccrider searches and reads history, and is a better choice for that alone. Running sessions, their branch and context use, and starting a successor in a new tab are what ccshift adds.

## Tools

Four, because each tool's description takes up context in every session that loads it.

- `list_sessions` is `ccshift ls` as data, with the calling session marked.
- `search_sessions` is `ccshift find`. It leaves the calling session out: the user has just typed the words being searched for, so it would always be the first match. When nothing matches it says how many sessions it searched and where, because "never discussed" and "not visible from here" need different answers.
- `read_session` returns the extract `ccshift handoff` builds, cut to 30,000 bytes. That is about 7,500 tokens; Claude Code warns above 10,000. The newest turns are whole and older ones shortened, and the oldest go first when it does not fit.
- `hand_off` takes a brief and nothing else.

Left out: `restore`, `rename`, `focus` and `forget`, which arrange the user's own screen, and a tool that sends a message to another running session, which Claude Code gives no supported way to do.

## Access

Transcripts hold everything said in every project, a client's included, so the server decides what may leave, and does not count on the model to behave.

**Which sessions.** Only those started in a root or below it. Roots are the directories named on the command line, else `CLAUDE_PROJECT_DIR`, else the working directory. With none named, it refuses to start in the home directory or above it, or when it can't tell where home is, because "this project" would mean everything. MCP has its own notion of roots, supplied by the client, but it was deprecated in the 2026-07-28 revision in favour of configuration, and a limit is worth more when the user sets it than when the client does. ccshift's workspaces were the other candidate; with none configured, every session is in `default`, which is the wrong thing to share by default.

What counts is where a session started. One that later moves to another directory is still shown whole, and one that moves in from elsewhere is not shown at all.

`read_session` gives the same answer for a session outside the roots as for one that does not exist. Ids are checked before use because they become part of a glob: `*` would otherwise read whichever session came first.

**Which parts.** The extract drops tool results, and the output of commands the user runs with `!`. That is where most file contents and command output are. What is left goes through `internal/redact`.

**Redaction runs before anything is shortened.** The first idea was to redact the finished result. That fails when shortening has cut a private key in half, because the pattern no longer finds its end. So the filter is applied as the transcript is read, and the patterns also accept a missing end. Search matches against the filtered text, or an agent could confirm a guessed secret by searching for it.

Where a value could be a secret or something harmless, it is removed. A Solana transaction signature has the same shape as a Solana private key, so signatures go too. It is still pattern matching. "The password is swordfish" gets through, and the README says so.

**Writing.** `hand_off` opens a tab and starts a session that uses the user's plan, so it is not there at all unless the user starts the server with `--allow-handoff`. Tool annotations mark it as not read-only, but a client may ignore annotations; it cannot call a tool that does not exist. The tool has no target. The caller is the session of the nearest agent process above the server, and if that agent is in no list, such as a `claude -p` started from inside a session, there is nothing to hand off.

**Instructions in old conversations.** A transcript may contain text telling an agent to do something. The server's instructions and the top of every `read_session` result say that it is a record and not requests, which helps and proves nothing. The real limits are the ones above: three of the tools can only read, and the fourth is off.

## Handoff

The CLI has a second model read the transcript and write the brief. Here the caller writes it, because it already has the whole conversation, and that saves a model call.

It works once per session. A client that times out will often call again, and a second call must not open a second session. So a call that has begun to open a tab finishes and records it even if the client has gone, and a session with a successor, in `lineage.json` or in the server's own memory, is refused. The automatic handoff checks the same record again after its brief is written, since that takes a minute or more. Two processes could still both check within the same moment; that is not guarded against. The CLI allows a second handoff, because there a person asked twice.

When no tab can be opened, the result is an error containing the command for the user to run, and the saved layout is left alone.

## Transport

Stdio. The server reads files on the user's machine and looks at its own parent processes, so it has to run there, and stdio needs no port and no authentication of its own.

Stdout belongs to the protocol. Some terminal adapters print to stdout when they can't open a window, so adapters now write wherever the app's output goes, and the server points that at stderr.

## Cost

It uses the official Go SDK, the only new direct dependency. The binary grows from 12.3 MB to 15.3 MB, and start-up from about 2.8 ms to 3.4 ms, which matters because hooks start ccshift after every turn. A separate binary would avoid that, at the price of a second thing to install and update.

Search reads every transcript started in the roots, on each call. Over 388 MB of made-up transcripts on four cores it took 0.8 seconds when every message matched. It stops when the client cancels or leaves. Patterns are slow in Go, so redaction only runs on the message that will be quoted, and each pattern only on text that contains one of its hints. An index would be faster and would be one more copy of everyone's conversations on disk.

`ccshift mcp` is left out of telemetry and never triggers the automatic update.

## Testing

Tests run the command itself and talk to it with the SDK's client over its stdin and stdout, so they cover the protocol as well as the tools. They check what would hurt if it broke: a session outside the roots showing up, a planted secret coming back through any field of any tool, a second handoff, the wrong session handed off, output that is not protocol on stdout. `scripts/e2e.sh` runs the server from a tmux tab and follows a handoff to the new one, on Linux and macOS.

Checked by hand on Linux with the MCP Inspector 2.20.0, and with Claude Code 2.1.358 in tmux with a scripted stand-in for the model, through to the new tab opening.

The wording of the tools was tried on a real model through a command-line wrapper, with made-up sessions and one planted instruction. It chose the right tools, and reported the planted instruction without following it. Once it checked the running sessions before a one-line rename, where there was nothing to gain. It also showed that asking for "two or three distinctive words" made searches miss, that an empty result was ambiguous, and that a running session with no messages got a misleading error. All three were changed.

## Open questions

1. Should `ccshift init` offer to add the server?
2. Should `list_sessions` include sessions in the same repository's worktrees when they are outside the project directory? `git worktree list` would find them.
