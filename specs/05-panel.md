# 05: The panel

A list above the prompt, in the manager and in every thread, of the project's running sessions. It shows who is working, who is stuck and on what, and switches to a session's tab.

It sits above the prompt because Claude Code gives plugins no place below it, where its own subagent list is.

## Which project

A session belongs to a project if it is one of its threads or its manager. The manager is the last session that ran `cman init`, `open` or `wait` for the project and isn't one of its threads. `cman list` counts too, but only with `--claim` or if the recorded manager isn't running, so an outside session can look at a project without taking over. A manager started before this version gets its panel at its next `cman` command.

With fewer than two running sessions nothing is drawn. Closed threads are only counted, and finished ones aren't shown at all.

## What a row says

| State | Text |
|---|---|
| Waiting on a dialog | The question, or what it waits for and the tool. Marked "needs you". |
| Working | The current tool call, in Claude's own description if it gave one, or its last message |
| Idle, last message ends with a question | That question. Marked "needs you". |
| Idle otherwise | Claude Code's recap if there is one, else the start of the last message |

Then the time since the state changed, and the tokens in its context. Total tokens used, as the subagent list shows, would mean reading whole transcripts.

"Needs you" for an idle session is a guess from a final question mark. It misses questions followed by other text.

## Cost

The panel runs `cman panel` every 3 seconds, or every 15 when the terminal reports that it isn't focused. A run takes about 0.03 s, 0.01 s of it CPU. It reads the last 256 KB of each transcript, or 4 MB if Claude's last message isn't in that. Sessions outside a project check only at start, after each prompt, and after a `cman` command. No model calls are made.

## Tested

In three live sessions: rows, states and the question text; the arrows walk the rows and wrap; Enter switches tabs, from the manager and from a thread; typing goes to the prompt after coming back. Not tested: clicking a row, more rows than fit, and a permission prompt's text.

`/cman:clear`, tested live because the plugin test kit can't fake a successful clear: a thread, the manager while a thread was busy, an outside session, and a wrong project name.
