# claude-man

Run a project from one Claude Code session. The **manager** answers quick questions itself and sends everything else to other Claude sessions, each in its own cmux tab. You can ask about their work later, or ask the manager to switch you to one.

Threads are ordinary interactive `claude` sessions, so they use your Claude subscription, not the API.

## Requirements

macOS, cmux, and Claude Code (tested with 2.1.358).

## Install

The repo is private, so you need the GitHub CLI signed in to an account that can read it (`gh auth login`, account `neriat`). From a clone:

```sh
claude plugin marketplace add "$PWD"
claude plugin install cman@cman
```

This downloads the released zip and checks its SHA-256; nothing is compiled. Claude Code shows the command that reads your GitHub login and asks you to confirm it.

To update after a new release, pull the clone, then:

```sh
claude plugin marketplace update cman
claude plugin update cman@cman
```

## Use

In a cmux tab:

```
/cman:manage my-project
```

Then talk to it:

- "Find out why the nightly job is slow"
- "Fix it, no worktree"
- "What did we find about the cache?"
- "I want to focus on the worker that does the migration"

To run a slash command in its own tab instead of in the manager, use `/cman:new-thread [nested skill] your prompt`:

```
/cman:new-thread linear-impl add retry to the price fetcher
/cman:new-thread find out why the nightly job is slow
```

The first runs `/linear-impl` in the new tab. The second names no skill, so it opens a plain task. Write the skill's name without its slash, and run `/cman:new-thread help` for more.

With the slash it works too, but Claude Code then also loads that command's instructions into the manager, which is told to ignore them.

### Add or remove a session

| Type | Where | What happens |
|---|---|---|
| `/cman:attach <session>` | Manager | Makes an existing session a thread. Name it by ID, name or description. If it isn't running, it reopens in a new tab. |
| `/cman:attach my-project` | Any other session | Adds this session to the project |
| `/cman:detach <thread>` | Manager | Takes the thread out of the project |
| `/cman:detach` | A thread | Takes this session out of its project |
| `/cman:clear` | Thread or manager | Clears the tab like `/clear`, but keeps its place in the project |
| `/cman:clear my-project [name]` | Any other session | Clears it and adds it as a new thread |

Detaching keeps the tab, the conversation and all files. A session you attach while it is running shows the panel after its next prompt.

Plain `/clear` starts a session the project doesn't know, so the tab leaves the project. After `/cman:clear`, the manager can still read the thread's earlier conversation, and a cleared manager starts again from its notes and thread list.

### Finish a thread

Run `/cman:done <thread>` in the manager, or `/cman:done` in the thread itself. It saves lasting findings to the project's notes, closes the tab and archives the thread. A thread that finishes itself sends its summary to the manager. You are asked first if the thread is still working or has work that isn't committed and pushed.

If the thread used a worktree and everything in it is pushed, the manager offers to delete the folder. Branches are never deleted, but ignored files such as `.env` go with the folder. A squash-merged branch that was deleted on GitHub counts as not pushed, so its worktree is kept.

A finished thread leaves the list and the panel. You can still ask about its work, or say "reopen the api thread" to bring it back.

### The panel

Once a project has a running thread, the manager and every thread show a panel above the prompt:

```
my-project · 1 needs you · ctrl+x tab, then ↑/↓ and Enter to switch
● manager  idle       Both threads are running.                    2m · 64k
○ api      working    Run the integration tests                   12m · 174k
○ db       needs you  Merge the migration first?                   3m · 90k
```

`●` marks the tab you are in. Each row shows what the session is doing, the question it is stuck on, or where it stopped, then how long it has been in that state and how full its context is. Press ctrl+x then tab, choose with the arrows, and press Enter to go to that tab; clicking a row works too. The selection starts on a session that needs you. ctrl+x ctrl+a collapses the panel.

The first thread in a new folder stops at Claude's trust prompt until you answer it in its tab.

## Where things are

- `skills/manage/SKILL.md`: how the manager behaves
- `skills/new-thread/`, `attach/`, `detach/`, `clear/`, `done/`: those commands
- `hooks/register.tsx`: the panel and `/cman:clear`
- `cmd/cman/`: the `cman` command they use
- `specs/`: the design, and what was tested
- `~/.claude-man/projects/`: your projects' notes, briefs and results

## Develop

Needs Go 1.25 or later and `jq`.

- `make test` runs the Go tests against a fake `cmux`, and the panel's tests.
- `make build && claude --plugin-dir .` runs your working copy without installing it.
- To release, raise `version` in `.claude-plugin/plugin.json`, commit, and run `scripts/release.sh`. It tags the commit, uploads the zip to GitHub Releases and points the marketplace at it. If it fails partway, fix the cause and run it again; it continues where it stopped.
- Every committed file ships in the zip unless `.gitattributes` marks it `export-ignore`. Add new development-only files there.
