package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

const (
	managerID = "22222222-2222-4222-8222-222222222222"
	threadID  = "33333333-3333-4333-8333-333333333333"
)

func (e *env) panel(id string) panelOutput {
	e.t.Helper()
	var out panelOutput
	if err := json.Unmarshal([]byte(e.must("panel", "--session", id)), &out); err != nil {
		e.t.Fatal(err)
	}
	return out
}

func TestPanel(t *testing.T) {
	e := setup(t, "ok")
	live := func(file, id, status, waitingFor string) {
		// Both entries need a running process, so they share this one's.
		e.write("claude/sessions/"+file+".json", fmt.Sprintf(
			`{"pid":%d,"sessionId":%q,"name":"demo-api","status":%q,"waitingFor":%q,"statusUpdatedAt":5}`,
			os.Getpid(), id, status, waitingFor))
	}
	live("1", managerID, "idle", "")
	live("2", threadID, "busy", "")
	e.write("claude/projects/p/"+managerID+".jsonl", "")
	e.write("claude/projects/p/"+threadID+".jsonl",
		`{"type":"assistant","message":{"usage":{"input_tokens":1,"cache_read_input_tokens":2,"cache_creation_input_tokens":3,"output_tokens":4},"content":[{"type":"tool_use","name":"Bash","input":{"command":"x","description":"Run tests"}}]}}`+"\n{half")
	e.addThread("api", threadID)
	e.addThread("gone", other)

	if got := e.panel(managerID); got.Project != "" || len(got.Rows) != 0 {
		t.Fatalf("a session outside any project got %+v", got)
	}
	// A thread that runs cman doesn't become the manager; another session does.
	t.Setenv("CLAUDE_CODE_SESSION_ID", threadID)
	e.must("list", "--project", "demo")
	if m := e.project.manager(); m != "" {
		t.Fatalf("thread became manager: %q", m)
	}
	t.Setenv("CLAUDE_CODE_SESSION_ID", managerID)
	e.must("list", "--project", "demo")

	got := e.panel(managerID)
	if got.Project != "demo" || got.Closed != 1 || len(got.Rows) != 2 {
		t.Fatalf("got %+v", got)
	}
	want := panelRow{SessionID: threadID, Name: "api", State: "busy", Detail: "Run tests", Since: 5, Context: 10}
	if got.Rows[0].Name != "manager" || !got.Rows[0].Self || got.Rows[1] != want {
		t.Fatalf("got %+v", got.Rows)
	}
	if rows := e.panel(threadID).Rows; rows[0].Self || !rows[1].Self {
		t.Fatalf("thread's own panel: %+v", rows)
	}
	e.fails("needs --session", "panel")
}

func TestActivity(t *testing.T) {
	msg := func(blocks string) string {
		return `{"type":"assistant","message":{"content":[` + blocks + `]}}` + "\n"
	}
	text := func(s string) string { b, _ := json.Marshal(s); return msg(`{"type":"text","text":` + string(b) + `}`) }
	recap := `{"type":"system","subtype":"away_summary","content":"Done. Next, merge. (turn off recaps in /config)"}` + "\n"
	ask := msg(`{"type":"tool_use","name":"AskUserQuestion","input":{"questions":[{"question":"Cats or dogs?"}]}}`)
	for _, c := range []struct {
		name, log, state, waitingFor, detail string
		needsYou                             bool
	}{
		{"question dialog", ask, stateWaiting, "input needed", "Cats or dogs?", true},
		{"permission", msg(`{"type":"tool_use","name":"Bash","input":{"command":"rm x"}}`), stateWaiting, "permission", "permission: Bash rm x", true},
		{"no detail", "", stateWaiting, "permission", "permission", true},
		{"mcp call hides content", msg(`{"type":"tool_use","name":"mcp__a__Save","input":{"description":"long text"}}`), stateBusy, "", "Save", false},
		{"unexpected input type", msg(`{"type":"tool_use","name":"Read","input":{"file_path":"/a/b.go","query":3}}`), stateBusy, "", "Read b.go", false},
		{"text", text("## **Plan**\nmore"), stateBusy, "", "Plan", false},
		{"markup removed", text("`api` is **done**."), stateIdle, "", "api is done.", false},
		{"ends with question", text("Done.\n\n**Merge it?**"), stateIdle, "", "Merge it?", true},
		{"question beats recap", text("Merge it?") + recap, stateIdle, "", "Merge it?", true},
		{"recap", text("All done.") + recap, stateIdle, "", "Done. Next, merge.", false},
		{"old recap", recap + text("All done."), stateIdle, "", "All done.", false},
		{"subagent ignored", text("Mine.") + strings.Replace(text("Theirs."), `{"type"`, `{"isSidechain":true,"type"`, 1), stateIdle, "", "Mine.", false},
	} {
		a, _ := parseActivity([]byte(c.log))
		if d, n := a.describe(c.state, c.waitingFor); d != c.detail || n != c.needsYou {
			t.Errorf("%s: got %q %v, want %q %v", c.name, d, n, c.detail, c.needsYou)
		}
	}
}

func TestActivityReadsFurtherBack(t *testing.T) {
	e := setup(t, "ok")
	filler := `{"type":"attachment","x":"` + strings.Repeat("a", 1000) + "\"}\n"
	e.write("t.jsonl", strings.Repeat(filler, 2000)+`{"type":"assistant","message":{"content":[{"type":"text","text":"Found"}]}}`+"\n"+strings.Repeat(filler, 1000))
	if a := readActivity(e.dir + "/t.jsonl"); a.text != "Found" {
		t.Fatalf("got %+v", a)
	}
}
