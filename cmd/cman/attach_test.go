package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func (e *env) attach(slug string) openResult {
	e.t.Helper()
	return decode[openResult](e.t, e.must("attach", slug, "--project", "demo", "--session", other))
}

func (e *env) wantThreads(n int) {
	e.t.Helper()
	if ts, err := e.project.threads(); err != nil || len(ts) != n {
		e.t.Fatalf("want %d threads, got %+v, %v", n, ts, err)
	}
}

func TestAttachRunning(t *testing.T) {
	e := setup(t, "ok")
	e.transcript(other, `{}`)
	e.setSession(other, "busy", 7)
	r := e.attach("old")
	if r.State != stateBusy || r.Name != "live name" || r.Since != 7 || r.Surface != "" {
		t.Fatalf("%+v", r)
	}
	e.wantThreads(1)
	if strings.Contains(e.log(), "new-surface") {
		t.Fatal("opened a tab for a running session")
	}
}

func TestAttachClosed(t *testing.T) {
	e := setup(t, "ok")
	e.transcript(other, `{"type":"mode"}`, `{"type":"user","cwd":"`+e.repo+`"}`)
	if r := e.attach("old"); r.State != stateBusy || r.Surface != "surface:42" || r.Name != "demo-old" {
		t.Fatalf("%+v", r)
	}
	for _, want := range []string{"--working-directory " + e.repo, "--resume " + other + " -n demo-old", "--focus false"} {
		if !strings.Contains(e.log(), want) {
			t.Errorf("missing %q:\n%s", want, e.log())
		}
	}
	e.wantThreads(1)
}

func TestAttachRefusals(t *testing.T) {
	e := setup(t, "error")
	refuse := func(want, slug, session string) {
		t.Helper()
		before, _ := e.project.threads()
		e.fails(want, "attach", slug, "--project", "demo", "--session", session)
		e.wantThreads(len(before))
	}
	refuse("needs --session", "a", "nope")
	refuse("invalid slug", "../a", other)
	refuse("no saved conversation", "a", other)
	e.transcript(other, `{"type":"mode"}`)
	refuse("doesn't say which folder", "a", other)
	e.transcript(other, `{"cwd":"/nope"}`)
	refuse("not an existing folder", "a", other)
	e.transcript(other, `{"cwd":"`+e.repo+`"}`)
	if r := e.attach("a"); r.State != stateFailed || r.Message == "" {
		t.Fatalf("%+v", r)
	}
	e.wantThreads(0)

	e.addThread("taken", threadID)
	refuse("already exists", "taken", other)
	refuse("already in project", "b", threadID)
	e.write(e.project.managerFile(), managerID+"\n")
	refuse("manages project", "b", managerID)
	if err := e.project.add(Thread{Slug: "c", SessionID: threadID}); err == nil {
		t.Fatal("added one session twice")
	}
}

func TestDetach(t *testing.T) {
	e := setup(t, "ok")
	e.transcript(other, `{}`)
	e.setSession(other, "busy", 7)
	e.attach("old")
	e.addThread("keep", threadID)
	e.write(e.project.result("old"), "done")

	e.fails("no thread", "detach", "nope", "--project", "demo")
	e.fails("--project is required", "detach", "old")
	e.must("detach", "old", "--project", "demo")
	e.wantThreads(1)
	if _, err := os.Stat(e.project.result("old")); err != nil {
		t.Fatal("result was removed")
	}
	if strings.Contains(e.log(), "close-surface") {
		t.Fatal("closed the tab")
	}

	e.attach("old")
	if out := e.must("detach", other); !strings.Contains(out, `"project": "demo"`) {
		t.Fatal(out)
	}
	e.wantThreads(1)
	e.fails("isn't in any project", "detach", other)
	e.write(e.project.managerFile(), managerID+"\n")
	e.fails("only threads can be detached", "detach", managerID)
}

func TestListKeepsRunningManager(t *testing.T) {
	e := setup(t, "ok")
	e.write(e.project.managerFile(), managerID+"\n")
	e.write("claude/sessions/9.json", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"status":"idle"}`, os.Getpid(), managerID))
	t.Setenv("CLAUDE_CODE_SESSION_ID", other)
	e.must("list", "--project", "demo")
	if m := e.project.manager(); m != managerID {
		t.Fatalf("list replaced a running manager with %s", m)
	}
	e.must("list", "--project", "demo", "--claim")
	if m := e.project.manager(); m != other {
		t.Fatalf("--claim didn't take over from %s", m)
	}
	e.write(e.project.managerFile(), managerID+"\n")
	os.Remove(e.dir + "/claude/sessions/9.json")
	e.must("list", "--project", "demo")
	if m := e.project.manager(); m != other {
		t.Fatalf("list kept a closed manager: %s", m)
	}
}
