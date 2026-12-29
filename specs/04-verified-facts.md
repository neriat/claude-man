# 04: Verified facts

Tested on 2026-12-29 with Claude Code 2.1.358 and cmux 0.65.2 on macOS, using throwaway tabs that are now closed.

## Confirmed by test

| Question | Result |
|---|---|
| Does `--session-id` survive the cmux `claude` wrapper? | Yes, including together with `--worktree`. |
| Does opening a tab move focus? | No, with `--focus false`. |
| Can a thread write its result outside its folder? | Yes, with `--add-dir`, without a prompt in auto mode. |
| Where do worktrees go? | `<repo>/.claude/worktrees/<name>`, on branch `worktree-<name>`. `.claude/` then shows as untracked in a repo that doesn't ignore it. |
| Is a thread stopped on a question visible? | Yes. Its session file has `status: "waiting"` and `waitingFor: "input needed"`; cmux reports `needsInput`. |
| Does `SendMessage` reach a thread by its `-n` name? | Yes. A reply finished within about a second. |
| How does such a message look in the transcript? | `isMeta: true` with `origin.kind: "peer"`, so `read` can't skip all meta messages. |
| What happens when a tab closes? | The session file disappears within about 2 seconds. The cmux record stays and can still say `idle`, so it can't be used to tell whether a session is live. |
| Does Claude lock the worktree it runs in? | Yes, with the reason `claude session <name> (pid <n> start <date>)`. |
| Can a closed worktree thread be resumed? | Yes, from its worktree folder, with its memory intact. |
| Can a tab be focused from the command line? | Yes. `cmux focus-panel` accepts tab and workspace IDs, and fails with "Surface not found" for an unknown tab. |

## Folder trust

Trust must be accepted once per folder, by you:

- Without `--worktree`, the tab shows "Trust this folder?" and no session registers until it is answered.
- With `--worktree`, Claude exits: "Error creating worktree: Workspace trust not yet accepted."

## Changed from the approved plan

**The manager watches threads with `cman wait`, not `notify_when_idle`.** Idle notices do work: all three requested in testing arrived, each with the thread's last message. But they arrived only after the manager's own turn ended, and each reported a finished turn. None reported that a thread was waiting on a question; those notices came only after the question was answered. The manager needs to tell you about a waiting thread, so it uses a background `cman wait`, which covers finished, waiting and closed alike.

**The plugin is named `cman`.** Claude Code reserves plugin names that start with `claude-`. The repo and `~/.claude-man` keep their names.

## Found while building

- A new session reports `idle` for about 0.3 seconds before it takes its first prompt, and has no transcript yet. `cman` doesn't count that as finished.
- A session whose turn ended while a background command still runs has status `shell`. `cman` reports it as `background`.
- cmux refuses to send keys to a tab that is showing a question, unless forced.

## End-to-end test

Run with a real manager session and a scratch repo. All passed:

- A trivial question was answered without a new tab.
- Two tasks ran as parallel threads without moving focus, and their summaries arrived unprompted: a finished `cman wait` does wake the manager.
- A code change landed in a worktree; one with "no worktree" landed in the main checkout.
- A follow-up went to the existing thread.
- A thread waiting on a question was reported with its tab name.
- After closing a thread and starting a new manager, earlier findings were still answered.
- A vague focus request gave a pick list, and choosing an option switched tabs. Focusing across workspaces works too.
- A session outside the project was found and named.
- `/status` in a thread showed the Claude account login.

## From the documentation, not tested

- `ANTHROPIC_API_KEY` and `ANTHROPIC_AUTH_TOKEN` take precedence over the subscription login.
- Messages are held for approval when the receiver bypasses permissions and the sender doesn't. Threads use your default mode, so this shouldn't occur.

## Not verified

- State shown for a permission prompt, as opposed to a question. Expected to be `waiting` as well.
- Focusing a tab in a different cmux window.
- The manager itself choosing to resume a thread. `cman open --resume` was tested directly, on a closed worktree thread.
- The session files in `~/.claude/sessions` are an internal format and may change between versions.
