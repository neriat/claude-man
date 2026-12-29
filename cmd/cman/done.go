package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type doneCheck struct {
	Project    string     `json:"project"`
	Slug       string     `json:"slug"`
	Title      string     `json:"title"`
	SessionID  string     `json:"session_id"`
	Past       []string   `json:"past_sessions,omitempty"`
	State      string     `json:"state"`
	WaitingFor string     `json:"waiting_for,omitempty"`
	Done       *time.Time `json:"done,omitempty"`
	Manager    string     `json:"manager,omitempty"` // its session name, if it is running
	Result     string     `json:"result,omitempty"`
	Notes      []string   `json:"notes"` // lines of notes.md about this thread
	Worktrees  []worktree `json:"worktrees"`
}

type worktree struct {
	Path        string   `json:"path"`
	Branch      string   `json:"branch,omitempty"`
	Uncommitted []string `json:"uncommitted,omitempty"`
	Unpushed    []string `json:"unpushed,omitempty"`
	Ignored     []string `json:"ignored,omitempty"` // deleted along with the folder
	StartedIn   bool     `json:"started_in,omitempty"`
	Keep        []string `json:"keep_because,omitempty"` // empty if it can be removed

	gitDir    string // of the whole repo
	staleLock bool   // left by a Claude session that has ended
}

// findThread takes a slug, or a session ID, which needs no project.
func findThread(project, target string) (*Project, *Thread, error) {
	var p *Project
	var err error
	if project == "" && uuidRE.MatchString(target) {
		if p, _, err = projectOf(target); err == nil && p == nil {
			err = fmt.Errorf("session %s isn't in any project", target)
		}
	} else {
		p, err = loadProject(project)
	}
	if err != nil {
		return nil, nil, err
	}
	ts, err := p.threads()
	if err != nil {
		return nil, nil, err
	}
	for i := range ts {
		if ts[i].Slug == target || ts[i].SessionID == target {
			return p, &ts[i], nil
		}
	}
	if p.manager() == target {
		return p, nil, fmt.Errorf("session %s is the manager of project %q, not one of its threads", target, p.Name)
	}
	return p, nil, fmt.Errorf("no thread %q in project %q", target, p.Name)
}

func checkDone(p *Project, t *Thread) (*doneCheck, error) {
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	c := &doneCheck{Project: p.Name, Slug: t.Slug, Title: t.Title, SessionID: t.SessionID, Past: t.Past, Done: t.Done,
		State: stateOf(live, t.SessionID), WaitingFor: live[t.SessionID].WaitingFor,
		Manager: live[p.manager()].Name, Notes: []string{}, Worktrees: []worktree{}}
	if _, err := os.Stat(p.result(t.Slug)); err == nil {
		c.Result = p.result(t.Slug)
	}
	notes, err := os.ReadFile(p.notes())
	if err != nil {
		return nil, err
	}
	for _, l := range strings.Split(string(notes), "\n") {
		if strings.Contains(l, "["+t.Slug+"]") {
			c.Notes = append(c.Notes, l)
		}
	}
	// Its own session doesn't count as using a worktree: finishing closes it.
	own := live[t.SessionID].PID
	delete(live, t.SessionID)
	paths, err := usedWorktrees(t)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		w, err := inspectWorktree(path, live, own)
		if err != nil {
			return nil, err
		}
		dir, err := resumeDir(t.SessionID, t.Cwd)
		w.StartedIn = err == nil && inside(dir, path)
		c.Worktrees = append(c.Worktrees, *w)
	}
	return c, nil
}

// finishThread archives a thread and closes its tab. A thread may finish
// itself; closing its tab then ends this process too, so that comes last.
func finishThread(p *Project, t *Thread, notes []string, force bool) error {
	if t.Done != nil {
		return fmt.Errorf("thread %q is already done", t.Slug)
	}
	live, err := liveSessions()
	if err != nil {
		return err
	}
	s, running := live[t.SessionID]
	var tab Tab
	if running {
		if s.Status != stateIdle && !force && t.SessionID != os.Getenv("CLAUDE_CODE_SESSION_ID") {
			return fmt.Errorf("thread %q is %s; use --force to finish it anyway", t.Slug, stateOf(live, t.SessionID))
		}
		if tab, err = findTab(t.SessionID); err != nil {
			return err
		}
	}
	if err := p.addNotes(t.Slug, notes); err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := p.setDone(t.SessionID, &now); err != nil || !running {
		return err
	}
	if err := closeTab(tab); err != nil {
		return errors.Join(err, p.setDone(t.SessionID, nil))
	}
	// Its worktree stays locked until the process has ended, which can be a
	// few seconds after the session leaves the registry.
	for deadline := time.Now().Add(registerTimeout / 2); !ended(s.PID) && time.Now().Before(deadline); {
		time.Sleep(pollEvery / 5)
	}
	return nil
}

func (p *Project) setDone(sessionID string, at *time.Time) error {
	return p.update(func(ts []Thread) ([]Thread, error) {
		for i := range ts {
			if ts[i].SessionID == sessionID {
				ts[i].Done = at
				return ts, nil
			}
		}
		return nil, fmt.Errorf("session %s is no longer in project %q", sessionID, p.Name)
	})
}

// addNotes appends to notes.md, leaving out what a failed earlier try saved.
func (p *Project) addNotes(slug string, notes []string) error {
	old, err := os.ReadFile(p.notes())
	if err != nil {
		return err
	}
	var add strings.Builder
	for _, n := range notes {
		n = "[" + slug + "] " + strings.Join(strings.Fields(n), " ")
		if !strings.Contains(string(old), n) {
			fmt.Fprintf(&add, "- %s %s\n", time.Now().Format(time.DateOnly), n)
		}
	}
	if add.Len() == 0 {
		return nil
	}
	text := add.String()
	if len(old) > 0 && old[len(old)-1] != '\n' {
		text = "\n" + text
	}
	f, err := os.OpenFile(p.notes(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--no-optional-locks", "-C", dir}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s failed in %s: %s", args[0], dir, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimRight(stdout.String(), "\n"), nil
}

// usedWorktrees finds the linked worktrees a thread worked in, from every
// folder its conversations mention being in. Skills create worktrees that
// cman never hears about, so what was saved at the start isn't enough.
func usedWorktrees(t *Thread) ([]string, error) {
	dirs := map[string]bool{t.Cwd: true}
	for _, id := range append(slices.Clone(t.Past), t.SessionID) {
		path := transcriptPath(id)
		if path == "" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		collectDirs(data, dirs)
	}
	var found []string
	for dir := range dirs {
		if _, err := existingDir(dir); dir == "" || err != nil {
			continue
		}
		out, err := git(dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
		if err != nil {
			continue // not in a git repo
		}
		l := strings.Split(out, "\n")
		if len(l) == 3 && l[1] != l[2] && !slices.Contains(found, l[0]) {
			found = append(found, l[0])
		}
	}
	slices.Sort(found)
	return found, nil
}

// collectDirs scans for the fields instead of decoding every line, since a
// transcript can be tens of megabytes. Quotes inside text are escaped, so
// text can't be mistaken for a field.
func collectDirs(data []byte, dirs map[string]bool) {
	for _, key := range []string{`"cwd":"`, `"worktreePath":"`} {
		for rest := data; ; {
			i := bytes.Index(rest, []byte(key))
			if i < 0 {
				break
			}
			rest = rest[i+len(key)-1:]
			end := 1
			for end < len(rest) && rest[end] != '"' && rest[end] != '\n' {
				if rest[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(rest) {
				break // half written
			}
			var dir string
			if json.Unmarshal(rest[:end+1], &dir) == nil && filepath.IsAbs(dir) {
				dirs[dir] = true
			}
			rest = rest[end:]
		}
	}
}

func inside(path, dir string) bool {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// Claude Code locks the worktree a session runs in, and names its process. The
// lock can outlive the session, for example when its tab is closed.
var claudeLockRE = regexp.MustCompile(`^claude .*\(pid (\d+)\b`)

func ended(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func lockEnded(reason string, ownPID int) bool {
	m := claudeLockRE.FindStringSubmatch(reason)
	if m == nil {
		return false
	}
	pid, err := strconv.Atoi(m[1])
	return err == nil && pid > 0 && (pid == ownPID || ended(pid))
}

// inspectWorktree lists what deleting a worktree would lose, and every reason
// not to. The process ownPID doesn't count as using it.
func inspectWorktree(path string, live map[string]Session, ownPID int) (*worktree, error) {
	w := &worktree{Path: path}
	var err error
	if w.gitDir, err = git(path, "rev-parse", "--path-format=absolute", "--git-common-dir"); err != nil {
		return nil, err
	}
	keep := func(format string, a ...any) { w.Keep = append(w.Keep, fmt.Sprintf(format, a...)) }

	status, err := git(path, "status", "--porcelain", "-z", "--untracked-files=normal", "--ignored=traditional", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	entries := strings.Split(status, "\x00")
	for i := 0; i < len(entries); i++ {
		e := entries[i]
		switch {
		case len(e) < 4:
		case strings.HasPrefix(e, "!! "):
			w.Ignored = append(w.Ignored, e[3:])
		default:
			w.Uncommitted = append(w.Uncommitted, e)
			if strings.ContainsAny(e[:2], "RC") {
				i++ // the old name follows
			}
		}
	}
	if n := len(w.Uncommitted); n > 0 {
		keep("%s not committed", count(n, "file"))
	}

	unpushed, err := git(path, "log", "--format=%h %s", "HEAD", "--not", "--remotes")
	if err != nil {
		return nil, err
	}
	if unpushed != "" {
		w.Unpushed = strings.Split(unpushed, "\n")
		keep("%s not on a remote", count(len(w.Unpushed), "commit"))
	}

	list, err := git(path, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	for _, block := range strings.Split(list, "\n\n") {
		lines := strings.Split(block, "\n")
		dir := strings.TrimPrefix(lines[0], "worktree ")
		if dir != path {
			if inside(dir, path) {
				keep("another worktree is inside it: %s", dir)
			}
			continue
		}
		for _, l := range lines[1:] {
			if name, ok := strings.CutPrefix(l, "branch refs/heads/"); ok {
				w.Branch = name
			}
			if why, ok := strings.CutPrefix(l, "locked"); ok {
				if w.staleLock = lockEnded(strings.TrimSpace(why), ownPID); !w.staleLock {
					keep("locked%s", why)
				}
			}
		}
	}

	for _, s := range live {
		if inside(s.Cwd, path) {
			keep("session %s is running in it", s.Name)
		}
	}
	w.Uncommitted, w.Unpushed, w.Ignored = firstFew(w.Uncommitted), firstFew(w.Unpushed), firstFew(w.Ignored)
	return w, nil
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

func firstFew(l []string) []string {
	const few = 20
	if len(l) <= few {
		return l
	}
	return append(l[:few:few], fmt.Sprintf("and %d more", len(l)-few))
}

// removeWorktree checks everything again right before deleting. The branch
// stays.
func removeWorktree(t *Thread, path string) (*worktree, error) {
	path, err := existingDir(path)
	if err != nil {
		return nil, err
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return nil, err
	}
	used, err := usedWorktrees(t)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(used, path) {
		return nil, fmt.Errorf("%s isn't a worktree that thread %q used", path, t.Slug)
	}
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	w, err := inspectWorktree(path, live, 0)
	if err != nil {
		return nil, err
	}
	if len(w.Keep) > 0 {
		return nil, fmt.Errorf("kept %s: %s", path, strings.Join(w.Keep, "; "))
	}
	if w.staleLock {
		if _, err := git(w.gitDir, "worktree", "unlock", path); err != nil {
			return nil, err
		}
	}
	_, err = git(w.gitDir, "worktree", "remove", path)
	return w, err
}
