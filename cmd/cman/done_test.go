package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (e *env) git(dir string, args ...string) {
	e.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		e.t.Fatalf("git %v: %s", args, out)
	}
}

// gitRepo makes e.repo a repo with one pushed commit and a pushed worktree,
// whose path it returns.
func (e *env) gitRepo() string {
	e.t.Helper()
	e.repo, _ = filepath.EvalSymlinks(e.repo)
	remote := filepath.Join(e.dir, "remote.git")
	e.git(e.dir, "init", "-q", "--bare", remote)
	e.git(e.repo, "init", "-q", "-b", "main")
	e.write(e.repo+"/.gitignore", ".env\n")
	e.git(e.repo, "add", ".")
	e.git(e.repo, "commit", "-q", "-m", "first")
	e.git(e.repo, "remote", "add", "origin", remote)
	e.git(e.repo, "push", "-q", "origin", "main")
	wt := e.repo + "/.claude/worktrees/w"
	e.git(e.repo, "worktree", "add", "-q", "-b", "feat/w", wt)
	return wt
}

func (e *env) check(target string, args ...string) doneCheck {
	e.t.Helper()
	return decode[doneCheck](e.t, e.must(append([]string{"done", target, "--check"}, args...)...))
}

// worked saves a conversation that moved from the repo into the worktree, as
// a skill that makes its own worktree does.
func (e *env) worked(id, wt string) {
	e.transcript(id, `{"cwd":"`+e.repo+`"}`, `{"cwd":"`+wt+`","x":"\"cwd\":\"/etc\""}`, `{"cwd":"/gone"}`, `{"cwd":"`+wt[:9])
}

func TestDoneCheck(t *testing.T) {
	e := setup(t, "ok")
	wt := e.gitRepo()
	e.addThread("a", other)
	if c := e.check("a", "--project", "demo"); c.State != stateNotStarted || len(c.Worktrees) != 0 {
		t.Fatalf("%+v", c)
	}
	e.worked(other, wt)
	e.write(wt+"/.env", "secret")
	e.write(e.project.notes(), "# Notes\n- x [a] one\n- x [b] two\n")
	saved, _ := os.ReadFile(filepath.Join(e.project.Dir, "threads.json"))
	c := e.check(other)
	if len(c.Worktrees) != 1 || len(c.Notes) != 1 || c.Slug != "a" {
		t.Fatalf("%+v", c)
	}
	if w := c.Worktrees[0]; w.Path != wt || w.Branch != "feat/w" || len(w.Keep) != 0 || len(w.Ignored) != 1 || w.StartedIn {
		t.Fatalf("%+v", w)
	}

	keeps := func(want string) {
		t.Helper()
		if k := strings.Join(e.check(other).Worktrees[0].Keep, ";"); !strings.Contains(k, want) {
			t.Fatalf("got %q, want %q", k, want)
		}
	}
	e.write(wt+"/new file", "x")
	keeps("1 file not committed")
	e.git(wt, "add", ".")
	e.git(wt, "commit", "-q", "-m", "work")
	keeps("1 commit not on a remote")
	e.git(wt, "push", "-q", "origin", "feat/w")
	e.git(e.repo, "worktree", "lock", "--reason", "busy agent", wt)
	keeps("locked busy agent")
	e.git(e.repo, "worktree", "unlock", wt)
	// Its own session doesn't count; another one does.
	e.write("claude/sessions/1.json", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"name":"me","status":"idle","cwd":%q}`, os.Getpid(), other, wt))
	keeps("")
	if k := e.check(other).Worktrees[0].Keep; len(k) != 0 {
		t.Fatal(k)
	}
	e.write("claude/sessions/2.json", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"name":"guest","status":"idle","cwd":%q}`, os.Getpid(), newID, wt+"/sub"))
	keeps("session guest is running in it")
	os.Remove(filepath.Join(e.dir, "claude/sessions/2.json"))
	// Claude's own lock counts only while another running process holds it.
	lock := func(pid int) {
		e.git(e.repo, "worktree", "lock", "--reason", fmt.Sprintf("claude session x (pid %d start Tue)", pid), wt)
	}
	lock(os.Getpid())
	if k := e.check(other).Worktrees[0].Keep; len(k) != 0 {
		t.Fatal(k)
	}
	e.git(e.repo, "worktree", "unlock", wt)
	lock(os.Getppid())
	keeps("locked claude session x")

	if now, _ := os.ReadFile(filepath.Join(e.project.Dir, "threads.json")); string(now) != string(saved) || strings.Contains(e.log(), "close-surface") {
		t.Fatal("--check changed something")
	}
	e.fails("can't be combined", "done", "a", "--project", "demo", "--check", "--force")
}

func TestDone(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", other)
	e.addThread("b", threadID)
	e.transcript(other, `{"cwd":"`+e.repo+`"}`)
	e.fails("no thread", "done", "nope", "--project", "demo")
	e.setSession(other, "busy", 1)
	e.fails("is busy", "done", "a", "--project", "demo", "--note", "x")
	if n, _ := os.ReadFile(e.project.notes()); strings.Contains(string(n), "[a]") {
		t.Fatal("saved a note for a refused finish")
	}

	// A tab that can't be closed: nothing is archived.
	e.write("bin/cmux", strings.Replace(fakeCmux, "case \"$1\" in", "[ \"$1\" = close-surface ] && [ -e \"$FAKE/stuck\" ] && exit 1\ncase \"$1\" in", 1))
	e.write("stuck", "")
	e.fails("close-surface failed", "done", "a", "--project", "demo", "--force", "--note", "x")
	if th, _ := e.project.thread("a"); th.Done != nil {
		t.Fatal("archived a thread whose tab is open")
	}
	os.Remove(filepath.Join(e.dir, "stuck"))

	// A thread finishing itself is busy, and needs no --force.
	t.Setenv("CLAUDE_CODE_SESSION_ID", other)
	e.must("done", other, "--note", "x", "--note", "two\nlines `$HOME`")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	notes, _ := os.ReadFile(e.project.notes())
	if strings.Count(string(notes), "[a] x\n") != 1 || !strings.Contains(string(notes), "[a] two lines `$HOME`\n") {
		t.Fatalf("%s", notes)
	}
	if !strings.Contains(e.log(), "close-surface --surface SURF") {
		t.Fatal("left the tab open")
	}
	os.Remove(filepath.Join(e.dir, "claude/sessions/1.json"))
	e.fails("already done", "done", "a", "--project", "demo")

	l := decode[listOutput](t, e.must("list", "--project", "demo"))
	if len(l.Threads) != 1 || l.Threads[0].Slug != "b" || l.Done != 1 {
		t.Fatalf("%+v", l)
	}
	if l = decode[listOutput](t, e.must("list", "--project", "demo", "--done")); len(l.Threads) != 2 || l.Threads[0].Done == nil {
		t.Fatalf("%+v", l)
	}
	if !strings.Contains(e.must("find", "a", "--project", "demo"), other) {
		t.Fatal("find lost a done thread")
	}
	if p, err := panel(threadID); err != nil || p.Closed != 1 { // b only
		t.Fatalf("%+v %v", p, err)
	}
	if r := decode[waitResult](t, e.must("wait", "a", "--project", "demo", "--timeout", "5")); r.State != stateDone {
		t.Fatalf("%+v", r)
	}
	e.fails("cman open a --project demo --resume", "attach", "z", "--project", "demo", "--session", other)
	e.must("open", "a", "--project", "demo", "--resume")
	if th, _ := e.project.thread("a"); th.Done != nil {
		t.Fatal("still done after reopening")
	}

	// Closed already, and reopened by hand after being finished.
	os.Remove(filepath.Join(e.dir, fmt.Sprintf("claude/sessions/%d.json", os.Getpid())))
	e.must("done", "a", "--project", "demo")
	e.setSession(other, "idle", 1)
	if l = decode[listOutput](t, e.must("list", "--project", "demo")); len(l.Threads) != 2 {
		t.Fatal("hid a running session")
	}
	if r := decode[openResult](t, e.must("open", "a", "--project", "demo", "--resume")); r.Surface != "" || r.State != stateIdle {
		t.Fatalf("%+v", r)
	}
	if th, _ := e.project.thread("a"); th.Done != nil {
		t.Fatal("still done")
	}
}

// The session leaves the registry before its process ends.
func TestDoneWaitsForProcess(t *testing.T) {
	e := setup(t, "ok")
	registerTimeout = 10 * time.Second
	e.addThread("a", other)
	proc := exec.Command("sleep", "0.4")
	if err := proc.Start(); err != nil {
		t.Fatal(err)
	}
	go proc.Wait()
	e.write("claude/sessions/1.json", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"status":"idle"}`, proc.Process.Pid, other))
	e.write("bin/cmux", strings.Replace(fakeCmux, "case \"$1\" in", "[ \"$1\" = close-surface ] && rm \"$CLAUDE_CONFIG_DIR/sessions/1.json\"\ncase \"$1\" in", 1))
	start := time.Now()
	e.must("done", "a", "--project", "demo")
	if took := time.Since(start); !ended(proc.Process.Pid) || took > 4*time.Second {
		t.Fatalf("returned after %s, ended: %v", took, ended(proc.Process.Pid))
	}
}

func TestRemoveWorktree(t *testing.T) {
	e := setup(t, "ok")
	wt := e.gitRepo()
	e.addThread("a", newID)
	e.project.update(func(ts []Thread) ([]Thread, error) { ts[0].Past = []string{other}; return ts, nil })
	refuse := func(want, path string) {
		t.Helper()
		e.fails(want, "remove-worktree", "a", "--project", "demo", "--path", path)
		if _, err := os.Stat(path); err != nil {
			t.Fatal("folder is gone")
		}
	}
	refuse("isn't a worktree that thread", wt)
	e.worked(other, wt) // only in a past session
	refuse("isn't a worktree that thread", e.repo)
	e.write(wt+"/x", "x")
	refuse("not committed", wt)
	e.git(wt, "add", ".")
	e.git(wt, "commit", "-q", "-m", "work")
	refuse("not on a remote", wt)
	e.git(wt, "push", "-q", "origin", "feat/w")
	e.git(e.repo, "worktree", "lock", wt)
	refuse("locked", wt)
	e.git(e.repo, "worktree", "unlock", wt)
	e.write("claude/sessions/1.json", fmt.Sprintf(`{"pid":%d,"sessionId":%q,"name":"me","status":"idle","cwd":%q}`, os.Getpid(), other, wt))
	refuse("running in it", wt)
	os.Remove(filepath.Join(e.dir, "claude/sessions/1.json"))
	nested := wt + "/.env"
	e.git(e.repo, "worktree", "add", "-q", "--detach", nested)
	refuse("another worktree is inside", wt)
	e.git(e.repo, "worktree", "remove", nested)

	gone := exec.Command("true")
	gone.Run()
	e.git(e.repo, "worktree", "lock", "--reason", fmt.Sprintf("claude session x (pid %d start Tue)", gone.Process.Pid), wt)
	e.must("remove-worktree", "a", "--project", "demo", "--path", wt)
	if _, err := os.Stat(wt); err == nil {
		t.Fatal("folder is still there")
	}
	e.git(e.repo, "rev-parse", "--verify", "feat/w")
}

func TestCollectDirsIsFast(t *testing.T) {
	line := `{"cwd":"/a/\"q\"","text":"` + strings.Repeat("x", 2000) + `"}` + "\n"
	data := []byte(strings.Repeat(line, 20000))
	dirs := map[string]bool{}
	start := time.Now()
	collectDirs(data, dirs)
	if took := time.Since(start); len(dirs) != 1 || !dirs[`/a/"q"`] || took > 2*time.Second {
		t.Fatalf("%v in %s", dirs, took)
	}
}
