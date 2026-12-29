package main

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

const (
	newID   = "44444444-4444-4444-8444-444444444444"
	newerID = "55555555-5555-4555-8555-555555555555"
)

func (e *env) rebind(args ...string) rebindResult {
	e.t.Helper()
	return decode[rebindResult](e.t, e.must(append([]string{"rebind"}, args...)...))
}

func TestRebindThread(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", other)
	e.addThread("b", threadID)
	want := rebindResult{Role: "thread", Project: "demo", Slug: "a"}
	if r := e.rebind("--from", other); r != want {
		t.Fatalf("%+v", r)
	}
	if th, _ := e.project.thread("a"); th.SessionID != other || th.Past != nil {
		t.Fatalf("checking changed the thread: %+v", th)
	}
	e.fails("takes no arguments here", "rebind", "--from", other, "--project", "elsewhere")
	e.fails("takes no arguments here", "rebind", "--from", other, "--slug", "x")
	e.fails("already thread", "rebind", "--from", other, "--to", threadID)
	e.rebind("--from", other, "--to", newID, "--project", "demo")
	e.rebind("--from", newID, "--to", newerID)
	if th, _ := e.project.thread("a"); th.SessionID != newerID || !slices.Equal(th.Past, []string{other, newID}) {
		t.Fatalf("%+v", th)
	}
	if out := decode[listOutput](t, e.must("list", "--project", "demo")); len(out.Threads) != 2 || len(out.Threads[0].Past) != 2 {
		t.Fatalf("%+v", out)
	}
	// The fake vault search finds the thread's first session.
	hits := decode[[]hit](t, e.must("find", "old", "--project", "demo", "--all"))
	if h := hits[len(hits)-1]; h.Source != "past_session" || h.Slug != "a" {
		t.Fatalf("%+v", hits)
	}
}

func TestRebindManager(t *testing.T) {
	e := setup(t, "ok")
	e.write(e.project.managerFile(), managerID+"\n")
	if r := e.rebind("--from", managerID); r.Role != "manager" || e.project.manager() != managerID {
		t.Fatalf("%+v", r)
	}
	e.rebind("--from", managerID, "--to", newID)
	if m := e.project.manager(); m != newID {
		t.Fatal(m)
	}
}

func TestRebindNew(t *testing.T) {
	e := setup(t, "ok")
	e.fails("Your projects: demo", "rebind", "--from", other)
	e.fails("no project", "rebind", "--from", other, "--project", "nope")
	e.fails("invalid thread name", "rebind", "--from", other, "--project", "demo", "--slug", "A b")
	e.fails("needs --from", "rebind")
	e.fails("isn't running", "rebind", "--from", other, "--to", newID, "--project", "demo")
	e.addThread("session", threadID)
	e.fails("already has a thread", "rebind", "--from", other, "--project", "demo", "--slug", "session")
	if r := e.rebind("--from", other, "--project", "demo"); r.Role != "new" || r.Slug != "session-2" {
		t.Fatalf("%+v", r)
	}
	e.wantThreads(1)
	time.AfterFunc(5*time.Millisecond, func() { e.setSession(newID, "idle", 1) })
	e.rebind("--from", other, "--to", newID, "--project", "demo")
	if th, err := e.project.thread("session-2"); err != nil || th.SessionID != newID {
		t.Fatalf("%+v %v", th, err)
	}
	// A cleared thread has no transcript yet, but can be closed.
	e.must("close", "session-2", "--project", "demo")
}

func TestWaitReportsCleared(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", other)
	e.transcript(other, `{}`)
	e.setSession(other, "busy", 1)
	time.AfterFunc(50*time.Millisecond, func() {
		e.write("claude/sessions/1.json", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"status":"idle","statusUpdatedAt":9}`, os.Getpid(), newID))
		e.project.update(func(ts []Thread) ([]Thread, error) { ts[0].SessionID = newID; return ts, nil })
	})
	if r := decode[waitResult](t, e.must("wait", "a", "--project", "demo", "--timeout", "5")); r.State != stateCleared {
		t.Fatalf("%+v", r)
	}
}
