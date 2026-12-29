---
description: "Finish a claude-man thread: save its findings to the project's notes, close its tab, archive it, and offer to remove its worktree. Use when the user runs /cman:done or says a thread is finished, done with, or can be wrapped up. In a manager: /cman:done <thread>. In a thread: /cman:done finishes that session. Never use it just because a thread went idle or reported success."
argument-hint: "[thread, or nothing when run in the thread itself]"
allowed-tools: Bash(cman *), Read, SendMessage, AskUserQuestion
---

# Finish a thread

Request: $ARGUMENTS

If the request is only `help`, explain the two forms in the description and stop. Only the user decides that a thread is finished.

## In a manager

If this session is managing a project (`cman:manage` is active here):

1. **Choose.** Match the request by meaning against `cman list --project <project>`. If several match, or none was named, ask with `AskUserQuestion`. For several threads, do steps 2 to 5 for each.
2. **Check.** Run `cman done <slug> --project <project> --check`. It changes nothing.
3. **Ask, only if** the `state` is `busy`, `waiting` or `background`, or a worktree has `uncommitted` or `unpushed` work. Say what is running or which files and commits, and that they stay on disk if the thread is finished now. Offer to finish anyway or to leave it open. Don't commit or push anything yourself.
4. **Finish.** Read `result`, or `cman read <slug> --project <project> --last 6` if there is none. Compare it with `notes` from the check and pick what is missing and still matters later: decisions, findings, links, and work left open. Then run

   `cman done <slug> --project <project> --note '<one line>' --note '<another>'`

   Use single quotes, one fact per note, and no date or slug, which are added for you. Leave `--note` out if nothing is missing. Don't edit `notes.md` for this: `--note` keeps the format that ties a note to its thread. Add `--force` only if the user agreed in step 3 to finish a running thread. This closes the tab, so a `cman wait` for the thread will end with `done`; ignore it.
5. **Offer the worktrees.** For each one without `keep_because`, ask whether to delete the folder. Give its path, and say that the branch stays, that everything in it is pushed, and which `ignored` files go with it (`.env` can't be recovered, `.venv` can be rebuilt). If `started_in` is true, add that the thread can't be reopened without the folder, only read. On a yes, run `cman remove-worktree <slug> --project <project> --path <path>`. If it refuses, say why and leave the folder alone; never delete one another way. For a worktree with `keep_because`, say it was kept and why, without asking.

End with a line or two: what was saved, what the thread left open, and which worktrees remain. "Reopen <thread>" brings it back (`cman open <slug> --resume`).

## In a thread

If this session isn't a manager, finish **this** session. If the request names another thread, tell the user to run this in the manager, and stop.

1. Run `cman done "$CLAUDE_CODE_SESSION_ID" --check`. If this session isn't in a project, say so and stop.
2. If something you started is still running, or a worktree has `uncommitted` or `unpushed` work, ask as in step 3 above.
3. Pick the notes as in step 4 above, from this conversation. If `result` exists and is out of date, update it.
4. Get the summary to the user somewhere they can still read it, because this tab closes at once. It says what you are saving, what is still open, and each worktree's path with whether it can be removed (you can't delete the one you are in).
   - **`manager` is set**: send it the summary in one `SendMessage`, starting with "Thread <slug> is finished."
   - **`manager` isn't set**: write the summary here, then ask with `AskUserQuestion` whether to close this tab now. Stop if the answer is no.
5. As the very last action, run `cman done "$CLAUDE_CODE_SESSION_ID" --note '<one line>'`, with single quotes. It closes this tab. If it fails, explain its message.
