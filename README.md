# claude-man

Run a project from one Claude Code session. The **manager** answers quick questions itself and sends everything else to other Claude sessions, each in its own cmux tab. You can ask about their work later, or ask the manager to switch you to one.

Threads are ordinary interactive `claude` sessions, so they use your Claude subscription, not the API.

## Requirements

macOS, cmux, Claude Code (tested with 2.1.358) and Go 1.25 or later to build.

## Install

```sh
make build
claude plugin marketplace add "$PWD"
claude plugin install cman@cman
```

To try it without installing: `make build && claude --plugin-dir .`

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

The first thread in a new folder stops at Claude's trust prompt until you answer it in its tab.

## Where things are

- `skills/manage/SKILL.md`: how the manager behaves
- `cmd/cman/`: the `cman` command it uses
- `specs/`: the design, and what was tested
- `~/.claude-man/projects/`: your projects' notes, briefs and results

## Develop

`make test` runs the tests against a fake `cmux`. After changing Go code, run `make build`. An installed plugin is a copy, so update it as well.
