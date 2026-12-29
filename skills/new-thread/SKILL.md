---
description: "Run a skill or task in a new cmux tab instead of here. Usage: /cman:new-thread [nested skill] your prompt. Example: /cman:new-thread linear-impl add retry to the price fetcher. Write the skill's name without its slash, or leave it out for a plain task."
argument-hint: "[nested skill] your prompt"
disable-model-invocation: true
allowed-tools: Bash(cman *), Read, SendMessage, AskUserQuestion
---

The user wants this to run in its own thread, not in this session:

<request>
$ARGUMENTS
</request>

**Never carry out the request here, even if it is small.**

If the user typed another slash command after `/cman:new-thread` (or its alias `/cman:detached`), Claude Code has also loaded that command's instructions into this conversation, and left its name out of the request above. Those instructions are for the thread. Do not follow any of them here: no tickets, branches, edits, or questions they call for. Use only the command's name and arguments, as shown in the user's message.

1. Work out what to run:
   - **Another slash command was typed**: that command, with the request as its arguments.
   - **The request starts with a command's name**, with or without `/`: that command, with the rest as its arguments. A word is a command's name if it is in your list of skills, or if `~/.claude/skills/<name>/SKILL.md`, `~/.claude/commands/<name>.md`, or the same path under the repo's `.claude/` exists. If it could just as well be an ordinary word, ask.
   - **Anything else**: a plain task.
   - **Empty, or only `help`**: open nothing. Show the usage below and stop.
2. If this session isn't managing a claude-man project yet, find the project whose `project.md` under `~/.claude-man/projects/` lists the current repo. If there isn't exactly one, ask the user which project to use or whether to create one. Then invoke the `cman:manage` skill for it.
3. For a command, follow "Run a slash command in a thread" in the `cman:manage` instructions; its brief is `/<name> <arguments>`. For a plain task, follow "Open a thread" there.

## Usage

Show this when asked for help. `/cman:detached` is an alias:

```
/cman:new-thread [nested skill] your prompt
```

| Example | What runs in the new tab |
|---|---|
| `/cman:new-thread linear-impl add retry to the price fetcher` | `/linear-impl add retry to the price fetcher` |
| `/cman:new-thread code-review high` | `/code-review high` |
| `/cman:new-thread find out why the nightly job is slow` | A plain task, with no skill |

- Write the nested skill's name without its slash. For a plugin's skill, include the plugin: `plugin:skill`.
- Everything after the name is passed to the skill unchanged.
- If the project has several repos, say which one to use.
