package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const other = "11111111-1111-4111-8111-111111111111"

// fakeCmux records its arguments. MODE decides what a new tab does.
const fakeCmux = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE/log"
case "$1" in
identify) echo '{"caller":{"pane_ref":"pane:7"}}' ;;
new-surface)
  echo "OK surface:42 pane:7 workspace:1"
  id=$(printf '%s' "$*" | sed -nE 's/.*--(session-id|resume) ([0-9a-f-]{36}).*/\2/p')
  if [ "$MODE" = ok ]; then
    printf '{"pid":%s,"sessionId":"%s","name":"n","status":"busy","statusUpdatedAt":1}' "$FAKE_PID" "$id" > "$CLAUDE_CONFIG_DIR/sessions/$FAKE_PID.json"
  fi ;;
read-screen)
  [ "$MODE" = trust ] && echo " Trust this folder?"
  [ "$MODE" = wterror ] && echo "Error creating worktree: Workspace trust not yet accepted."
  [ "$MODE" = error ] && echo "Error: something broke"
  true ;;
sessions) echo '{"sessions":[{"surface_id":"SURF","workspace_id":"WORK"}]}' ;;
vault) echo '{"sessions":[{"agent":"claude","session_id":"` + other + `","title":"old   work","cwd":"/x"},{"agent":"codex","session_id":"c"}]}' ;;
esac
`

type env struct {
	t       *testing.T
	dir     string
	repo    string
	project *Project
}

func setup(t *testing.T, mode string) *env {
	t.Helper()
	e := &env{t: t, dir: t.TempDir()}
	for _, d := range []string{"bin", "claude/sessions", "claude/projects/p", "repo"} {
		if err := os.MkdirAll(filepath.Join(e.dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.repo = filepath.Join(e.dir, "repo")
	e.write("bin/cmux", fakeCmux)
	os.Chmod(filepath.Join(e.dir, "bin/cmux"), 0o755)
	t.Setenv("PATH", filepath.Join(e.dir, "bin")+":"+os.Getenv("PATH"))
	t.Setenv("CMAN_HOME", filepath.Join(e.dir, "state"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(e.dir, "claude"))
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("FAKE", e.dir)
	t.Setenv("FAKE_PID", fmt.Sprint(os.Getpid()))
	t.Setenv("MODE", mode)
	pollEvery, registerTimeout = 10*time.Millisecond, 150*time.Millisecond
	e.must("init", "demo", "--goal", "Ship it", "--repo", e.repo)
	p, err := loadProject("demo")
	if err != nil {
		t.Fatal(err)
	}
	e.project = p
	return e
}

func (e *env) write(path, text string) {
	e.t.Helper()
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.dir, path)
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) must(args ...string) string {
	e.t.Helper()
	var out bytes.Buffer
	if err := run(args, &out); err != nil {
		e.t.Fatalf("cman %s: %v", strings.Join(args, " "), err)
	}
	return out.String()
}

func (e *env) fails(want string, args ...string) {
	e.t.Helper()
	if err := run(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), want) {
		e.t.Fatalf("cman %s: got error %v, want one containing %q", strings.Join(args, " "), err, want)
	}
}

func (e *env) log() string {
	data, _ := os.ReadFile(filepath.Join(e.dir, "log"))
	return string(data)
}

// addThread saves a thread without launching anything.
func (e *env) addThread(slug, id string) {
	e.t.Helper()
	if err := e.project.add(Thread{Slug: slug, Title: slug, SessionID: id, Cwd: e.repo}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) setSession(id, status string, at int64) {
	e.write("claude/sessions/1.json", fmt.Sprintf(`{"pid":%d,"sessionId":"%s","name":"live name","status":"%s","statusUpdatedAt":%d,"waitingFor":"input needed"}`, os.Getpid(), id, status, at))
}

func (e *env) transcript(id string, lines ...string) {
	e.write("claude/projects/p/"+id+".jsonl", strings.Join(lines, "\n")+"\n")
}

func decode[T any](t *testing.T, s string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%v in %s", err, s)
	}
	return v
}

func TestInit(t *testing.T) {
	e := setup(t, "ok")
	e.fails("already exists", "init", "demo", "--goal", "x")
	e.fails("invalid project name", "init", "../evil", "--goal", "x")
	e.fails("needs --goal", "init", "fresh")
	e.fails("not an existing folder", "init", "fresh", "--goal", "x", "--repo", "/nope")
	e.fails("no project", "list", "--project", "fresh")
}

func TestOpenLaunchesInteractiveSubscriptionSession(t *testing.T) {
	e := setup(t, "ok")
	e.fails("write the brief first", "open", "fix-bug", "--project", "demo", "--cwd", e.repo)
	e.write(e.project.brief("fix-bug"), "do it")
	r := decode[openResult](t, e.must("open", "fix-bug", "--project", "demo", "--cwd", e.repo))
	if r.State != stateBusy || r.Name != "demo-fix-bug" || r.Surface != "surface:42" || !uuidRE.MatchString(r.SessionID) {
		t.Fatalf("unexpected result %+v", r)
	}
	log := e.log()
	for _, want := range []string{"--pane pane:7", "--focus false", "unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN; claude ", "--session-id " + r.SessionID + " -n demo-fix-bug 'Read "} {
		if !strings.Contains(log, want) {
			t.Errorf("launch is missing %q:\n%s", want, log)
		}
	}
	for _, bad := range []string{" -p ", "--print", "--bare", "--worktree"} {
		if strings.Contains(log, bad) {
			t.Errorf("launch must not contain %q", bad)
		}
	}
	e.fails("already exists", "open", "fix-bug", "--project", "demo", "--cwd", e.repo)
}

func TestOpenVerbatim(t *testing.T) {
	e := setup(t, "ok")
	e.write(e.project.brief("dash"), "-p hi")
	e.fails("can't start with a dash", "open", "dash", "--project", "demo", "--cwd", e.repo, "--verbatim")
	text := "/linear-impl it's \"$HOME\" `date`\nsecond line"
	e.write(e.project.brief("a"), text)
	e.must("open", "a", "--project", "demo", "--cwd", e.repo, "--verbatim")
	_, command, ok := strings.Cut(strings.TrimSpace(e.log()), "--command ")
	if !ok || strings.Contains(command, "\n") {
		t.Fatalf("want a one-line command, got %q", command)
	}
	// Run the command with a claude that prints its last argument.
	e.write("bin/claude", "#!/bin/sh\nfor a; do :; done\nprintf %s \"$a\"\n")
	os.Chmod(filepath.Join(e.dir, "bin/claude"), 0o755)
	command, _, _ = strings.Cut(command, "\nread-screen")
	out, err := exec.Command("sh", "-c", command).Output()
	if err != nil || string(out) != text {
		t.Fatalf("claude got %q, %v", out, err)
	}
}

func TestOpenWorktree(t *testing.T) {
	e := setup(t, "ok")
	e.write(e.project.brief("a"), "do it")
	e.fails("isn't a git repo", "open", "a", "--project", "demo", "--cwd", e.repo, "--worktree")
	git := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", e.repo, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git: %s", out)
		}
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "--no-gpg-sign", "-m", "x")
	e.must("open", "a", "--project", "demo", "--cwd", e.repo, "--worktree")
	if !strings.Contains(e.log(), "--worktree demo-a 'Read ") {
		t.Errorf("no worktree flag:\n%s", e.log())
	}
}

func TestOpenProblems(t *testing.T) {
	for mode, want := range map[string]struct {
		state string
		saved bool
	}{
		"trust":   {stateNeedsTrust, true},
		"wterror": {stateFailed, false},
		"error":   {stateFailed, false},
		"silent":  {stateStarting, true},
	} {
		t.Run(mode, func(t *testing.T) {
			e := setup(t, mode)
			e.write(e.project.brief("a"), "do it")
			r := decode[openResult](t, e.must("open", "a", "--project", "demo", "--cwd", e.repo))
			ts, _ := e.project.threads()
			if r.State != want.state || r.Message == "" || (len(ts) == 1) != want.saved {
				t.Fatalf("got %+v with %d threads saved", r, len(ts))
			}
		})
	}
}

func TestResume(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", other)
	e.fails("no saved conversation", "open", "a", "--project", "demo", "--resume")
	wt := filepath.Join(e.dir, "worktree")
	e.transcript(other, `{"type":"mode"}`, `{"type":"user","cwd":"`+wt+`","message":{"content":"hi"}}`)
	e.fails("can't resume", "open", "a", "--project", "demo", "--resume")
	os.Mkdir(wt, 0o755)
	e.must("open", "a", "--project", "demo", "--resume")
	if !strings.Contains(e.log(), "--working-directory "+wt) || !strings.Contains(e.log(), "--resume "+other+" -n demo-a") {
		t.Errorf("wrong resume:\n%s", e.log())
	}
	e.fails("already open", "open", "a", "--project", "demo", "--resume")
}

func TestWait(t *testing.T) {
	wait := func(e *env, since string) waitResult {
		return decode[waitResult](t, e.must("wait", "a", "--project", "demo", "--since", since, "--timeout", "0"))
	}
	t.Run("finished", func(t *testing.T) {
		e := setup(t, "ok")
		e.addThread("a", other)
		e.transcript(other, `{}`)
		e.setSession(other, "idle", 200)
		e.write(e.project.result("a"), "done")
		if r := wait(e, "100"); r.State != stateIdle || r.Since != 200 || r.Result == "" || !r.ResultUpdated {
			t.Fatalf("%+v", r)
		}
		if r := wait(e, "200"); r.State != stateTimeout {
			t.Fatalf("an old idle must not count: %+v", r)
		}
	})
	t.Run("idle before first prompt", func(t *testing.T) {
		e := setup(t, "ok")
		e.addThread("a", other)
		e.setSession(other, "idle", 200)
		if r := wait(e, "100"); r.State != stateTimeout {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("waiting", func(t *testing.T) {
		e := setup(t, "ok")
		e.addThread("a", other)
		e.setSession(other, "waiting", 200)
		if r := wait(e, "100"); r.State != stateWaiting || r.WaitingFor != "input needed" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("background command still running", func(t *testing.T) {
		e := setup(t, "ok")
		e.addThread("a", other)
		e.setSession(other, "shell", 200)
		if r := wait(e, "100"); r.State != stateBackground {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("closed or never started", func(t *testing.T) {
		e := setup(t, "ok")
		e.addThread("a", other)
		if r := wait(e, "0"); r.State != stateTimeout {
			t.Fatalf("never started: %+v", r)
		}
		e.transcript(other, `{}`)
		r := decode[waitResult](t, e.must("wait", "a", "--project", "demo", "--timeout", "5"))
		if r.State != stateClosed {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("turns idle while waiting", func(t *testing.T) {
		e := setup(t, "ok")
		e.addThread("a", other)
		e.transcript(other, `{}`)
		e.setSession(other, "busy", 100)
		time.AfterFunc(50*time.Millisecond, func() { e.setSession(other, "idle", 300) })
		r := decode[waitResult](t, e.must("wait", "a", "--project", "demo", "--since", "50", "--timeout", "5"))
		if r.State != stateIdle || r.Since != 300 {
			t.Fatalf("%+v", r)
		}
	})
}

func TestListIgnoresDeadSessions(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", other)
	e.transcript(other, `{}`)
	e.write("claude/sessions/2.json", `{"pid":99999999,"sessionId":"`+other+`","status":"idle"}`)
	e.setSession("22222222-2222-4222-8222-222222222222", "busy", 1)
	out := decode[listOutput](t, e.must("list", "--project", "demo", "--all"))
	if len(out.Threads) != 1 || out.Threads[0].State != stateClosed {
		t.Fatalf("%+v", out.Threads)
	}
	if len(out.Others) != 1 || out.Others[0].Name != "live name" {
		t.Fatalf("%+v", out.Others)
	}
}

func TestRead(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", other)
	e.transcript(other,
		`{"type":"user","message":{"content":"first ask"}}`,
		`{"type":"user","isMeta":true,"message":{"content":"INJECTED"}}`,
		`{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"NOTIFICATION"}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"SECRET"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","content":"TOOLOUT"}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"content":[{"type":"text","text":"SUBAGENT"}]}}`,
		`{"type":"user","isMeta":true,"origin":{"kind":"peer","name":"mgr","body":"follow up"},"message":{"content":"WRAPPED"}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"`+strings.Repeat("x", 200000)+`END"}]}}`,
		`{"type":"assistant","mess`)
	out := e.must("read", "a", "--project", "demo")
	for _, want := range []string{"first ask", "Session mgr", "follow up", "xEND", "last 3 of 3"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"INJECTED", "NOTIFICATION", "SECRET", "TOOLOUT", "SUBAGENT", "WRAPPED"} {
		if strings.Contains(out, bad) {
			t.Errorf("must not contain %q", bad)
		}
	}
	if out = e.must("read", other, "--last", "1"); strings.Contains(out, "first ask") || !strings.Contains(out, "last 1 of 3") {
		t.Error("--last was ignored")
	}
}

func TestFind(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", "22222222-2222-4222-8222-222222222222")
	e.write(e.project.result("a"), "intro\nThe Cache TTL was wrong\n")
	hits := decode[[]hit](t, e.must("find", "ttl", "cache", "--project", "demo"))
	if len(hits) != 1 || hits[0].Source != "result" || hits[0].Snippet != "The Cache TTL was wrong" {
		t.Fatalf("%+v", hits)
	}
	hits = decode[[]hit](t, e.must("find", "ttl", "--project", "demo", "--all"))
	if len(hits) != 2 || hits[1].SessionID != other || hits[1].Title != "old work" {
		t.Fatalf("%+v", hits)
	}
	if out := e.must("find", "absent", "--project", "demo"); strings.TrimSpace(out) != "[]" {
		t.Fatalf("got %s", out)
	}
}

func TestFocusAndClose(t *testing.T) {
	e := setup(t, "ok")
	e.addThread("a", other)
	e.fails("isn't running", "focus", "a", "--project", "demo")
	e.fails("isn't running", "close", "a", "--project", "demo")
	e.setSession(other, "busy", 1)
	e.must("focus", other)
	if !strings.Contains(e.log(), "focus-panel --panel SURF --workspace WORK") {
		t.Error(e.log())
	}
	e.fails("is busy", "close", "a", "--project", "demo")
	if strings.Contains(e.log(), "close-surface") {
		t.Fatal("closed a busy thread")
	}
	e.must("close", "a", "--project", "demo", "--force")
	if !strings.Contains(e.log(), "close-surface --surface SURF --workspace WORK --force") {
		t.Error(e.log())
	}
}

func TestParallelAdds(t *testing.T) {
	e := setup(t, "ok")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() { e.project.add(Thread{Slug: fmt.Sprintf("t%d", i), SessionID: fmt.Sprint(i)}) })
	}
	wg.Wait()
	if ts, err := e.project.threads(); err != nil || len(ts) != 20 {
		t.Fatalf("%d threads, %v", len(ts), err)
	}
}

func TestLaunchCommandQuoting(t *testing.T) {
	dir := "/tmp/it's $HOME"
	out, err := exec.Command("sh", "-c", strings.Replace(launchCommand(dir, "-n x"), "claude", "printf '%s\\n'", 1)).Output()
	if err != nil || !strings.Contains(string(out), dir) {
		t.Fatalf("%s %v", out, err)
	}
}
