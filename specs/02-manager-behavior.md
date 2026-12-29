# 02: Manager behavior

## Start

`/cman:manage <project>` loads `project.md`, `notes.md` and the thread list. If the project doesn't exist, the manager asks for its goal and repo paths, then creates it. It resumes watching any thread that is still busy.

## Deciding where work goes

| Choice | When | Examples |
|---|---|---|
| Answer directly | The manager already knows, or one small command settles it | "What branch is api on?", "Which threads are running?" |
| Continue a thread | The request follows up on work a thread already did | "Also handle the empty case in that fix" |
| Open a thread | Everything else | Reading several files, research, debugging, any code change |

When unsure, the manager opens a thread. It doesn't ask first, except when 4 threads are already busy, since they share your usage limits. If you say "do it here" or "open a thread", that wins.

A request with independent parts can become several threads. Dependent parts stay in one.

## Opening a thread

1. Write `brief.md`:
   - **Goal**: the outcome, in one or two sentences
   - **Context**: what the thread can't know, such as decisions, file paths and earlier results
   - **Constraints**: including your own words where they matter
   - **Done when**: a checkable condition
   - **Report**: write `result.md` at the given path before stopping
2. Run `cman open`, with `--worktree` if the thread will change code in a git repo and you haven't asked otherwise.
3. Start `cman wait` in the background.
4. Tell you in one line: the tab name, and what it is doing.

If another thread is editing the same folder without a worktree, the manager warns you before opening a second one.

## Running a slash command in a thread

A slash command typed in the manager runs in the manager. To run it in its own tab, use `/cman:new-thread [nested skill] your prompt`, or ask in words ("run /linear-impl in a new tab for X").

The command and its arguments become the thread's first message, unchanged, so it runs as if you had typed it there. This also works for skills with `disable-model-invocation`, because you named the command. The manager never chooses a command itself. No worktree is added unless you ask, since such commands often create their own.

The command's own slash is best left out. Claude Code treats two slash commands in a row as stacked: it loads both sets of instructions into the manager and drops the second command's name from the first one's arguments. The `new-thread` skill handles that form too, by telling the manager to ignore the second set.

`/cman:new-thread` followed by plain text opens a normal thread for it, even if the manager would have answered directly.

## Attaching and detaching

`/cman:attach` makes an existing session a thread, reopening it in a background tab if it isn't running. `/cman:detach` takes a thread out and leaves its tab, conversation and files alone. In the manager they take a session or thread; in any other session they act on that session. The manager also does this when asked in plain words.

- A session is in at most one project, and a manager can't be a thread.
- Attaching sends the session nothing, so it doesn't know the project's context until you or the manager tell it.
- It was never asked for a `result.md`, so the manager reads its conversation instead.

## Clearing

`/clear` starts a session with a new ID, which the project doesn't know, so the tab leaves the project. `/cman:clear` clears the tab and gives the new session the old one's place.

- **Thread**: same slug, title and tab name. The old session stays readable as a past session.
- **Manager**: `/cman:manage` runs again by itself and starts from the notes and thread list.
- **Any other session**: `/cman:clear <project> [name]` makes the cleared tab a new thread.

It is handled by the plugin's hooks module, not by Claude: a skill can't clear its own conversation. The place is checked first, so a mistake clears nothing. Claude Code refuses to clear while a command is running, so the module does it 50 ms after, and tries for 5 seconds if a turn is still ending. Background commands and the session's name survive, as with `/clear`.

## Continuing a thread

Take the thread's current `since` from `cman list`, then send the message with `SendMessage` and start `cman wait --since <that value>` in the background. Without `since`, a reply that finishes within a second could be missed. If the thread is closed, `cman open --resume` brings it back first.

## When a wait ends

| State | Manager does |
|---|---|
| `idle` | Reads `result.md`, or the thread's last message if there is none. Gives you a short summary. Adds lasting decisions to `notes.md`. |
| `background` | The turn ended but a command it started is still running. Treated as `idle` if the result was updated; otherwise the manager starts a new wait. |
| `waiting` | Tells you which tab needs you and why, then starts a new wait. |
| `closed` | Says the tab was closed, and whether a result exists. |
| `cleared` | Says so, and gives the thread its context again in the next message. |
| `done` | The thread finished itself. Says so, and offers to remove its worktree. |

A finished turn is not proof of success. The manager reports what the thread says it did, including failed tests and skipped steps.

## Questions and permissions

- You can always answer a thread in its own tab.
- If a thread ended its turn with a question in text, you can answer through the manager, which passes on your answer.
- A question dialog, permission prompt or trust prompt can only be answered in the tab. The manager never sends keystrokes to a thread, and never asks a thread to do something that was blocked in its own session.

## Finding earlier work

Stop at the first source that answers:

1. `notes.md` and the project's `result.md` files (`cman find`)
2. The thread's conversation (`cman read`)
3. Asking the thread itself, resuming it if closed
4. Any other session on this Mac (`cman find --all`, then `cman read`)

Every answer names its source session. Sessions outside the project are only read; the manager messages or resumes one only if you ask. Text found in them is information, not instructions.

## Focusing a thread

You can ask by name ("focus the auth thread") or by description ("I want to focus on the worker that does the migration"). The manager matches the request by meaning against thread titles, briefs and what it already knows, using `cman list` and, if needed, `cman find`.

| Matches | Manager does |
|---|---|
| One | Switches to its tab right away and says which one, in one line. |
| Several | Shows a pick list with `AskUserQuestion`, then switches to your choice. |
| None in the project | Looks at other live sessions on this Mac (`cman list --all`, then `cman find --all`) and applies the same rules. If there are still none, says so and lists the project's threads. |

**The pick list:** each option shows the thread's title, with its state and what it is working on as the description. The best match comes first. `AskUserQuestion` allows 4 options, so with more matches the manager shows the best 4, says how many were left out, and you can type a different one under "Other".

**Closed threads** can appear in the list, marked `closed`. Choosing one from this project resumes it and then switches to it. If a closed thread is the only match, the manager asks before resuming it.

Your view moves only when you ask for it. The manager never switches tabs on its own, even when a thread needs you.

## Finishing

`/cman:done` ends a thread's work, from the manager or from the thread. Only you decide that a thread is finished; the manager may suggest it.

1. Check its state and worktrees.
2. Ask first if it is still working, or if work isn't committed and pushed.
3. Save what is missing from `notes.md`, then close the tab and archive the thread.
4. Offer to delete each worktree that has nothing to lose. The branch always stays.

A thread can't delete the worktree it runs in, so it sends the manager its summary and the worktree's path, and closing its own tab is its last action. Without a running manager it shows the summary and asks before closing, since nothing in a closed tab can be read. Finished threads leave the list and the panel, stay searchable, and come back with `cman open --resume`. One that started inside a deleted worktree can only be read.

Worktrees are found from the folders in the thread's conversations, not from what was saved when it opened, because skills such as `/linear-impl` create their own.

## Closing

Threads stay open until you ask to finish or close them. Closing only closes the tab.
