---
description: "Clear this tab like /clear, but keep it in its claude-man project. In a thread or manager: /cman:clear. In any other session: /cman:clear <project> [thread name] clears it and adds it as a new thread."
argument-hint: "[project] [thread name], only outside a project"
disable-model-invocation: true
---

The cman plugin's own code handles this command, so these instructions are only read when that code isn't running in this session. Nothing was cleared.

Tell the user that, and suggest restarting this session with `claude --resume` and trying again. Do nothing else.
