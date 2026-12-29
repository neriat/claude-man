# 01: Overview

claude-man gives you the Claude Desktop "Projects" experience locally. You talk to one **manager** session. Work that is more than a quick answer runs in its own Claude session, in a new cmux tab, and you can ask the manager about that work later.

## Terms

| Term | Meaning |
|---|---|
| Project | A named body of work with a goal, notes and threads. It can span several repos. |
| Manager | The Claude session you talk to. It delegates, tracks and summarizes. One per project. |
| Thread | An ordinary interactive Claude session in its own cmux tab, working on one task. |
| Brief | The task description the manager writes for a thread. |
| Result | The short report a thread writes when it finishes. |

## Goals

1. Keep the manager's context small, so one session can run a project for a long time.
2. Keep every thread visible. You can open its tab, read it, and type in it at any time.
3. Answer "what did we find about X?" from past work, naming the session the answer came from.
4. Jump to any thread by describing it, without hunting through tabs.
5. See at a glance which thread is stuck, and on what.
6. Use only the Claude subscription.

## Non-goals

- Running outside cmux, on several machines, or in the cloud.
- Managing agents other than Claude Code.
- Approving permission or folder-trust prompts for you.
- Merging worktrees or deleting them.

## Decisions

| Topic | Decision |
|---|---|
| Scope | One manager per project; several managers can run side by side. |
| Lookup | The project's own threads first, then any Claude session on this Mac. |
| Placement | A background tab in the manager's own pane. Focus does not move. |
| Isolation | Threads that change code in a git repo use `claude --worktree`. Read-only threads, folders without git, and threads where you ask for no worktree run in the folder itself. |
| Language | `cman` is written in Go with only the standard library, compiled to one binary. Chosen over Python for startup time (about 30 ms less per call), at the cost of a build step. |
| Billing | Threads are interactive `claude` sessions, never `claude -p` or `--bare`. They use the login `claude` already has. `cman` doesn't clear `ANTHROPIC_API_KEY` or `ANTHROPIC_AUTH_TOKEN`, and either one, if set, overrides the subscription login. |

## Parts

- **`/cman:manage <project>`**: a skill that turns the current session into the manager ([02](02-manager-behavior.md)).
- **`cman`**: a small Go program that handles tabs, session lookup and project state ([03](03-cman-cli.md)).

- **The panel**: a plugin hooks module that draws the project's sessions above the prompt ([05](05-panel.md)).

There is no daemon, MCP server or custom message bus. Claude Code's `SendMessage` carries messages between sessions.
