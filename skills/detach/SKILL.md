---
description: "Take a session out of its claude-man project. Its tab, conversation and files stay. Use when the user runs /cman:detach or asks to remove or detach a thread or session from a project. In a manager: /cman:detach <thread>. In a thread: /cman:detach removes that session. To run a task in a new tab, use /cman:new-thread instead."
argument-hint: "[thread, or nothing when run in the thread itself]"
allowed-tools: Bash(cman *), AskUserQuestion
---

# Detach a session

Request: $ARGUMENTS

- **Only `help`**: explain the two forms in the description and stop.
- **It describes a task, or starts with a skill's name**: the user probably meant `/cman:new-thread`. Detach nothing, do none of the task, and ask.
- **This session is managing a project** (`cman:manage` is active here): match the request by meaning against `cman list --project <project>`. If several match, or no thread was named, ask with `AskUserQuestion`. Then run `cman detach <slug> --project <project>`. If a `cman wait` for it is still running, ignore it when it ends.
- **Any other session, nothing named**: run `cman detach "$CLAUDE_CODE_SESSION_ID"`.
- **Any other session, a thread named**: ask which project if it isn't clear, then run `cman detach <slug> --project <project>`.

Tell the user which thread left which project, and that its tab and conversation are untouched. `/cman:attach` adds it back. If the thread's work is finished, `/cman:done` fits better: it saves the findings and closes the tab. Don't close the tab unless they ask. Never edit `threads.json` yourself.
