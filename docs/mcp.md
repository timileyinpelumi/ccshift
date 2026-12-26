# MCP server

`ccshift mcp` serves your sessions to a coding agent over stdio.

```sh
claude mcp add --scope user ccshift -- ccshift mcp
claude mcp remove ccshift
```

## Tools

**`list_sessions`** returns the sessions running now: name, directory, branch, status, context used and how long each has been running. The session making the call is marked.

**`search_sessions`** takes `words` and returns the 10 newest sessions with a message that contains all of them, with an excerpt:

```json
{
  "total": 2,
  "matches": [
    {
      "session_id": "7f3c2a10-5b1e-4c8a-9d2f-1a2b3c4d5e6f",
      "title": "api · PAY-2193",
      "directory": "/home/dev/acme/api",
      "last_active": "10m",
      "excerpt": "the refund webhook retries forever when the provider returns 409"
    }
  ]
}
```

**`read_session`** takes a `session_id` and returns what was asked, answered and changed, up to 30,000 bytes. The newest turns are complete and older ones are shortened.

**`hand_off`** takes a `brief`, opens a new tab and starts a session there that reads it. It hands off the session the agent is in, once. It needs a flag:

```sh
claude mcp add --scope user ccshift -- ccshift mcp --allow-handoff
```

## Which sessions an agent sees

The ones that were started in the project directory or below it. To share others, name their directories:

```sh
claude mcp add --scope user ccshift -- ccshift mcp ~/dev/work ~/dev/shared
```

Worktrees outside the project directory have to be named too. In your home directory, `ccshift mcp` starts only with a directory named.

## What is left out

- Tool results, and the output of commands you run with `!`. File names and the first line of each command are kept.
- API keys, tokens, passwords, private keys and seed phrases. They are matched by pattern and replaced with `[redacted]`.

## Other clients

Any client that starts stdio servers can run `ccshift mcp`. Name the directory to share, since clients differ in where they start servers:

```json
{
  "mcpServers": {
    "ccshift": { "command": "ccshift", "args": ["mcp", "/home/you/dev/work"] }
  }
}
```

If you set `CLAUDE_CONFIG_DIR` or `XDG_STATE_HOME`, pass them in the server's `env`.
