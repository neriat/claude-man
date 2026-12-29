# 03: `cman` command line

A Go program using only the standard library. The source is in `cmd/cman/`, and `make build` compiles it to `bin/cman`, which Claude Code puts on the `PATH` while the plugin is enabled. The binary is not committed. Releases carry a zip of the plugin with a universal macOS binary, and the marketplace installs from that zip.

Every command prints JSON, except `read`, which prints text. Errors go to stderr as one sentence with exit code 1.

All commands take `--project <name>`, except `init`. `read` and `focus` don't need it when given a session ID.

## Commands

### `init <project> --goal <text> [--repo <path>]...`
Creates the project folder. Refuses if it exists. Names use `a-z`, `0-9` and `-`.

### `open <slug> --cwd <path> [--title <text>] [--worktree] [--verbatim]`
Requires `brief.md` to exist and the slug to be unused. Then:

1. Generate the session ID and save the thread to `threads.json`.
2. Open a tab in the caller's pane, without focus, running:
   ```
   unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN;
   claude --add-dir <thread folder> --session-id <id> -n <project>-<slug> [--worktree <project>-<slug>] '<prompt>'
   ```
   The prompt only points to the brief, so its contents never need shell quoting. `--add-dir` takes several values, so it must not come right before the prompt.
   With `--verbatim`, the first message is the content of `brief.md` itself, which lets it be a slash command. The shell reads it from the file. The request to write `result.md` then goes in `--append-system-prompt`.
3. Wait up to 30 seconds for the session to register.

Output: `{"slug", "name", "session_id", "surface", "state", "since"}`. `name` is the `SendMessage` address. `since` is passed to `wait`.

If the session doesn't register, `state` is one of these, and the last screen lines are included:

| State | Meaning |
|---|---|
| `needs_trust` | The tab shows the folder-trust prompt. You answer it there. |
| `starting` | Still not registered after 30 seconds, for an unknown reason. |
| `failed` | Claude printed an error. The thread is removed from `threads.json`, so the slug can be reused. An untrusted folder with `--worktree` ends here, and the message says to run `claude` there once. |

`open <slug> --resume` reopens a closed thread by its saved session ID, in the folder it last ran in. It refuses if the session is live, so one conversation never runs twice.

### `attach <slug> --project <p> --session <id> [--title <text>]`
Makes an existing session a thread. If it is running, no tab is opened and the output has its current name and state. If not, it reopens like `open --resume`, with the same output; the thread is not kept if its folder is gone or Claude fails to start. Refuses a used slug, a session with no saved conversation, a manager, and a session that is already in a project.

### `detach <slug|session-id> [--project <p>]`
Removes the thread from `threads.json` and nothing else. With a session ID, `--project` isn't needed.

### `wait <slug> [--since <ms>] [--timeout <s>]`
Blocks until the thread's status changes after `since` (default: now) to `idle`, `waiting` or `background`, or the session is gone. Prints `{"slug", "state", "waiting_for", "since", "result", "result_updated"}`. `result` is the path, or empty if there is none; `result_updated` says whether it was written after the given `since`. If the thread moved to a new session through `/cman:clear`, the state is `cleared`. If it was finished with `done`, it is `done` instead of `closed`. Pass the printed `since` to the next `wait` so nothing in between is missed. Checks once a second. Timeout defaults to 6 hours and reports `"state": "timeout"`.

A thread that has never started, for example because of a trust prompt, is not treated as closed; `wait` keeps waiting for it.

### `list [--all] [--done] [--claim]`
Every thread with its slug, `SendMessage` name, title, session ID, folder, creation time, `since`, and live state: `busy`, `idle`, `waiting`, `background` (turn ended, but a command it started is still running), `closed` or `not_started`. `--all` adds every other live Claude session on this Mac. Finished threads are only counted, in `done_threads`, unless they are running again; `--done` lists them too. `--claim` makes the caller the project's manager even if another one is running; `/cman:manage` uses it when it starts.

### `find <query> [--all]`
Searches titles, briefs, results and notes in the project. `--all` also runs `cmux vault search`. Hits in a session from before a `/cman:clear` have source `past_session` and the thread's slug. Each hit has a source, session ID, title, live state and snippet.

### `read <slug|session-id> [--last <n>]`
Prints the conversation as text: your messages, messages from other sessions, and Claude's replies. Leaves out thinking, tool calls, tool output and subagent traffic. `--last` defaults to 20 messages.

### `focus <slug|session-id>`
Finds the session's current tab and workspace, then runs `cmux focus-panel --panel <surface> --workspace <workspace>`. A session ID works for sessions outside the project too. Fails if the session is closed (the message suggests `open --resume`) or isn't running in a cmux tab. Choosing between several matches is the manager's job; this command takes exactly one target.

### `close <slug>`
Closes the tab. Refuses while the thread is `busy` or `waiting`, unless `--force` is given. State files, conversation and worktree are kept.

### `done <slug|session-id> [--project <p>] --check`
Changes nothing. Prints the thread's state, the manager's session name if it is running, the thread's lines in `notes.md`, and every linked worktree it worked in: `branch`, `uncommitted`, `unpushed`, `ignored`, `started_in`, and `keep_because`, which is empty if the folder can be removed. The thread's own session doesn't count as using it.

### `done <slug|session-id> [--project <p>] [--note <text>]... [--force]`
Adds the notes to `notes.md`, marks the thread done and closes its tab. Refuses while it is `busy`, `waiting` or `background` without `--force`, unless the thread calls it on itself. If the tab can't be closed, the thread isn't marked.

### `remove-worktree <slug> --project <p> --path <path>`
Deletes a worktree folder with `git worktree remove`, without `--force`, and keeps the branch. Checks again first, and refuses if the thread never worked in it, or it is the main checkout, has uncommitted files or commits on no remote, is locked (a lock left by a Claude session that has ended doesn't count), has another worktree inside it, or a running session is in it.

### `panel --session <session-id>`
What the panel draws for that session: `{"project", "now", "rows", "closed"}`, with one row per running session of its project, the manager first. `project` is empty if the session belongs to none. See [05](05-panel.md).

### `rebind --from <id> [--to <id>] [--project <p>] [--slug <slug>]`
Used by `/cman:clear`. Gives a tab's place in its project to its next session: a thread's old session ID moves to `past_sessions`, a manager's is replaced. A session outside a project becomes a new thread of `--project`, called `session`, `session-2` and so on unless `--slug` is given. Without `--to` it only checks. Prints `{"role", "project", "slug"}`.

## State

```
~/.claude-man/projects/<project>/
  project.md            goal, standing instructions, repo paths
  notes.md              lasting decisions and findings
  manager               session ID of the manager
  threads.json          slug, title, session_id, cwd, worktree, created, past_sessions, done
  threads/<slug>/brief.md
  threads/<slug>/result.md
```

`threads.json` is written to a temporary file and renamed, under a lock, so parallel `open` calls are safe. Live state and tab IDs are never saved.

## Where live data comes from

| Data | Source |
|---|---|
| Whether a session is live, and its state | `~/.claude/sessions/<pid>.json`, matched by `sessionId`, with the process checked |
| Tab, transcript path, last folder | `cmux sessions list --json --session <id>` |
| Mac-wide search | `cmux vault search <query> --json` |

If a source is missing or has an unexpected shape, the command fails and names it.
