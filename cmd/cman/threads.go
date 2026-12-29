package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Shortened by tests.
var (
	pollEvery       = time.Second
	registerTimeout = 30 * time.Second
)

type openOptions struct {
	Cwd      string
	Title    string
	Worktree bool
	Verbatim bool // send brief.md itself as the first message
}

type openResult struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	SessionID string `json:"session_id"`
	Surface   string `json:"surface"`
	State     string `json:"state"`
	Since     int64  `json:"since"`
	Message   string `json:"message,omitempty"`
	Screen    string `json:"screen,omitempty"`
}

func newUUID() string {
	b := make([]byte, 16)
	rand.Read(b) // never fails, per crypto/rand
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// launchCommand starts Claude on the subscription login: either API variable
// would take precedence over it. --add-dir takes several values, so another
// flag must follow it before any prompt.
func launchCommand(threadDir, rest string) string {
	return "unset ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN; claude --add-dir " + shellQuote(threadDir) + " " + rest
}

func openThread(p *Project, slug string, o openOptions) (*openResult, error) {
	if err := checkName("slug", slug); err != nil {
		return nil, err
	}
	if o.Cwd == "" {
		return nil, errors.New("open needs --cwd")
	}
	cwd, err := existingDir(o.Cwd)
	if err != nil {
		return nil, err
	}
	brief, err := os.ReadFile(p.brief(slug))
	if err != nil || strings.TrimSpace(string(brief)) == "" {
		return nil, fmt.Errorf("write the brief first, at %s", p.brief(slug))
	}
	if o.Verbatim && brief[0] == '-' {
		return nil, errors.New("a --verbatim message can't start with a dash: claude would read it as a flag")
	}
	if o.Worktree && exec.Command("git", "-C", cwd, "rev-parse", "--verify", "-q", "HEAD").Run() != nil {
		return nil, fmt.Errorf("%s isn't a git repo with at least one commit, so --worktree can't be used", cwd)
	}
	if o.Title == "" {
		o.Title = strings.ReplaceAll(slug, "-", " ")
	}
	pane, err := callerPane()
	if err != nil {
		return nil, err
	}
	t := Thread{Slug: slug, Title: o.Title, SessionID: newUUID(), Cwd: cwd, Worktree: o.Worktree, Created: time.Now().UTC().Truncate(time.Second)}
	if err := p.add(t); err != nil {
		return nil, err
	}
	name := p.address(slug)
	args := "--session-id " + t.SessionID + " -n " + name
	if o.Worktree {
		args += " --worktree " + name
	}
	if o.Verbatim {
		// A slash command only runs if it is the whole first message, so the
		// report request goes in the system prompt. The shell reads the
		// message from the file, so its contents never need quoting.
		report := fmt.Sprintf("When you finish the user's first request, also write a short report to %s: what was done, what was verified and how, links, and anything skipped or still open. Keep it up to date after follow-ups.", p.result(slug))
		args += " --append-system-prompt " + shellQuote(report) + ` "$(cat ` + shellQuote(p.brief(slug)) + `)"`
	} else {
		args += " " + shellQuote(fmt.Sprintf("Read %s and carry out the task it describes. Before you stop, write your report to %s.", p.brief(slug), p.result(slug)))
	}
	res, err := launch(p, t, pane, cwd, args)
	if err != nil || res.State == stateFailed {
		if rmErr := p.remove(t.SessionID); rmErr != nil {
			return nil, errors.Join(err, rmErr)
		}
	}
	return res, err
}

func resumeThread(p *Project, slug string) (*openResult, error) {
	t, err := p.thread(slug)
	if err != nil {
		return nil, err
	}
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	if s, ok := live[t.SessionID]; ok {
		if t.Done == nil {
			return nil, fmt.Errorf("thread %q is already open", slug)
		}
		return &openResult{Slug: slug, Name: s.Name, SessionID: t.SessionID, State: stateOf(live, t.SessionID), Since: s.StatusUpdatedAt,
			Message: "The session was already running, so no tab was opened."}, p.setDone(t.SessionID, nil)
	}
	cwd, err := resumeDir(t.SessionID, t.Cwd)
	if err != nil {
		return nil, fmt.Errorf("can't resume %q: %w", slug, err)
	}
	pane, err := callerPane()
	if err != nil {
		return nil, err
	}
	res, err := launchResumed(p, *t, pane, cwd)
	if err == nil && res.State != stateFailed && t.Done != nil {
		err = p.setDone(t.SessionID, nil)
	}
	return res, err
}

// resumeDir is the folder a saved conversation must be resumed in: Claude
// files it under the one it started in, which for a worktree thread is the
// worktree.
func resumeDir(sessionID, fallback string) (string, error) {
	path := transcriptPath(sessionID)
	if path == "" {
		return "", fmt.Errorf("session %s has no saved conversation", sessionID)
	}
	cwd := firstCwd(path)
	if cwd == "" {
		cwd = fallback
	}
	if cwd == "" {
		return "", fmt.Errorf("the conversation of session %s doesn't say which folder it ran in", sessionID)
	}
	dir, err := existingDir(cwd)
	if err != nil {
		return "", fmt.Errorf("%w (the conversation can still be read with cman read)", err)
	}
	return dir, nil
}

func launchResumed(p *Project, t Thread, pane, cwd string) (*openResult, error) {
	return launch(p, t, pane, cwd, "--resume "+t.SessionID+" -n "+p.address(t.Slug))
}

// attachSession makes an existing session a thread, reopening it in a new tab
// if it isn't running.
func attachSession(p *Project, slug, sessionID, title string) (*openResult, error) {
	if err := checkName("slug", slug); err != nil {
		return nil, err
	}
	if !uuidRE.MatchString(sessionID) {
		return nil, errors.New("attach needs --session <session-id>")
	}
	switch in, ts, err := projectOf(sessionID); {
	case err != nil:
		return nil, err
	case in != nil && in.manager() == sessionID:
		return nil, fmt.Errorf("session %s manages project %q, so it can't be a thread", sessionID, in.Name)
	case in != nil:
		for _, t := range ts {
			if t.SessionID == sessionID && t.Done != nil {
				return nil, fmt.Errorf("session %s is the finished thread %q of project %q; bring it back with cman open %s --project %s --resume", sessionID, t.Slug, in.Name, t.Slug, in.Name)
			}
		}
		return nil, fmt.Errorf("session %s is already in project %q; detach it there first", sessionID, in.Name)
	}
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	if title == "" {
		title = strings.ReplaceAll(slug, "-", " ")
	}
	t := Thread{Slug: slug, Title: title, SessionID: sessionID, Created: time.Now().UTC().Truncate(time.Second)}
	if s, ok := live[sessionID]; ok {
		t.Cwd = s.Cwd
		if err := p.add(t); err != nil {
			return nil, err
		}
		return &openResult{Slug: slug, Name: s.Name, SessionID: sessionID, State: stateOf(live, sessionID), Since: s.StatusUpdatedAt,
			Message: "The session was already running, so no tab was opened."}, nil
	}
	if t.Cwd, err = resumeDir(sessionID, ""); err != nil {
		return nil, err
	}
	pane, err := callerPane()
	if err != nil {
		return nil, err
	}
	if err := p.add(t); err != nil {
		return nil, err
	}
	res, err := launchResumed(p, t, pane, t.Cwd)
	if err != nil || res.State == stateFailed {
		if rmErr := p.remove(sessionID); rmErr != nil {
			return nil, errors.Join(err, rmErr)
		}
	}
	return res, err
}

// detachSession takes a thread out of its project. Its tab, conversation and
// files stay.
func detachSession(project, target string) (*Thread, *Project, error) {
	p, t, err := findThread(project, target)
	if err != nil {
		return nil, nil, err
	}
	return t, p, p.remove(t.SessionID)
}

var errorLineRE = regexp.MustCompile(`(?m)^(Error\b.*|No conversation found.*|.*command not found.*)$`)

func launch(p *Project, t Thread, pane, cwd, args string) (*openResult, error) {
	res := &openResult{Slug: t.Slug, Name: p.address(t.Slug), SessionID: t.SessionID, Since: time.Now().UnixMilli()}
	var err error
	if res.Surface, err = newTab(pane, cwd, launchCommand(p.threadDir(t.Slug), args)); err != nil {
		return nil, err
	}
	for deadline := time.Now().Add(registerTimeout); ; time.Sleep(pollEvery / 2) {
		live, err := liveSessions()
		if err != nil {
			return nil, err
		}
		if s, ok := live[t.SessionID]; ok && s.Status != "" {
			res.State = stateOf(live, t.SessionID)
			return res, nil
		}
		res.Screen = screen(res.Surface)
		switch {
		case strings.Contains(res.Screen, "trust not yet accepted"):
			res.State = stateFailed
			res.Message = "You haven't trusted this folder yet. Run claude once in " + cwd + ", accept the trust prompt, then open the thread again."
			return res, nil
		case strings.Contains(res.Screen, "Trust this folder?"):
			res.State = stateNeedsTrust
			res.Message = "The tab is asking whether you trust " + cwd + ". Answer it there and the thread will start."
			return res, nil
		case errorLineRE.MatchString(res.Screen):
			res.State = stateFailed
			res.Message = errorLineRE.FindString(res.Screen)
			return res, nil
		}
		if time.Now().After(deadline) {
			res.State = stateStarting
			res.Message = "Claude hasn't started yet; check the tab."
			return res, nil
		}
	}
}

type waitResult struct {
	Slug          string `json:"slug"`
	State         string `json:"state"`
	WaitingFor    string `json:"waiting_for,omitempty"`
	Since         int64  `json:"since"`
	Result        string `json:"result"`
	ResultUpdated bool   `json:"result_updated"`
}

func waitThread(p *Project, slug string, since int64, timeout time.Duration) (*waitResult, error) {
	t, err := p.thread(slug)
	if err != nil {
		return nil, err
	}
	res := &waitResult{Slug: slug, Since: since}
	missing := 0
	for deadline := time.Now().Add(timeout); ; time.Sleep(pollEvery) {
		live, err := liveSessions()
		if err != nil {
			return nil, err
		}
		s := live[t.SessionID]
		state := stateOf(live, t.SessionID)
		done := false
		if now, err := p.thread(slug); err == nil && now.SessionID != t.SessionID {
			state, done = stateCleared, true
			res.Since = time.Now().UnixMilli()
		}
		switch state {
		case stateIdle, stateWaiting, stateBackground:
			missing = 0
			if done = s.StatusUpdatedAt > since; done {
				res.WaitingFor, res.Since = s.WaitingFor, s.StatusUpdatedAt
			}
		case stateClosed:
			// Look twice, in case the registry was being rewritten.
			missing++
			if done = missing > 1; done {
				if now, err := p.thread(slug); err == nil && now.Done != nil {
					state = stateDone
				}
			}
		default:
			missing = 0
		}
		if !done && time.Now().After(deadline) {
			state, done = stateTimeout, true
		}
		if done {
			res.State = state
			if info, err := os.Stat(p.result(slug)); err == nil {
				res.Result = p.result(slug)
				res.ResultUpdated = info.ModTime().UnixMilli() > since
			}
			return res, nil
		}
	}
}

type listRow struct {
	Slug       string     `json:"slug,omitempty"`
	Name       string     `json:"name"`
	Title      string     `json:"title,omitempty"`
	SessionID  string     `json:"session_id"`
	State      string     `json:"state"`
	WaitingFor string     `json:"waiting_for,omitempty"`
	Since      int64      `json:"since,omitempty"`
	Cwd        string     `json:"cwd"`
	Worktree   bool       `json:"worktree,omitempty"`
	Created    *time.Time `json:"created,omitempty"`
	Result     string     `json:"result,omitempty"`
	Past       []string   `json:"past_sessions,omitempty"`
	Done       *time.Time `json:"done,omitempty"`
}

type listOutput struct {
	Threads []listRow `json:"threads"`
	Done    int       `json:"done_threads,omitempty"` // left out of threads
	Others  []listRow `json:"other_sessions,omitempty"`
}

func listThreads(p *Project, all, done bool) (*listOutput, error) {
	ts, err := p.threads()
	if err != nil {
		return nil, err
	}
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	out := &listOutput{Threads: []listRow{}}
	known := map[string]bool{os.Getenv("CLAUDE_CODE_SESSION_ID"): true}
	for _, t := range ts {
		known[t.SessionID] = true
		s, running := live[t.SessionID]
		if t.Done != nil && !running && !done {
			out.Done++
			continue
		}
		row := listRow{Slug: t.Slug, Name: p.address(t.Slug), Title: t.Title, SessionID: t.SessionID,
			State: stateOf(live, t.SessionID), WaitingFor: s.WaitingFor, Since: s.StatusUpdatedAt,
			Cwd: t.Cwd, Worktree: t.Worktree, Created: &t.Created, Past: t.Past, Done: t.Done}
		if s.Name != "" {
			row.Name = s.Name // you may have renamed it
		}
		if _, err := os.Stat(p.result(t.Slug)); err == nil {
			row.Result = p.result(t.Slug)
		}
		out.Threads = append(out.Threads, row)
	}
	if all {
		for id, s := range live {
			if !known[id] {
				out.Others = append(out.Others, listRow{Name: s.Name, SessionID: id, State: stateOf(live, id), WaitingFor: s.WaitingFor, Cwd: s.Cwd})
			}
		}
		sort.Slice(out.Others, func(i, j int) bool { return out.Others[i].Name < out.Others[j].Name })
	}
	return out, nil
}

// resolveSession turns a slug or session ID into a session ID.
func resolveSession(project, target string) (string, error) {
	if uuidRE.MatchString(target) {
		return target, nil
	}
	p, err := loadProject(project)
	if err != nil {
		return "", err
	}
	t, err := p.thread(target)
	if err != nil {
		return "", err
	}
	return t.SessionID, nil
}

type focusResult struct {
	Name      string `json:"name"`
	SessionID string `json:"session_id"`
	State     string `json:"state"`
}

func focusSession(id string) (*focusResult, error) {
	live, err := liveSessions()
	if err != nil {
		return nil, err
	}
	s, ok := live[id]
	if !ok {
		return nil, fmt.Errorf("session %s isn't running; reopen a project thread with cman open <slug> --resume", id)
	}
	tab, err := findTab(id)
	if err != nil {
		return nil, err
	}
	if _, err := cmux("focus-panel", "--panel", tab.Surface, "--workspace", tab.Workspace); err != nil {
		return nil, err
	}
	return &focusResult{Name: s.Name, SessionID: id, State: stateOf(live, id)}, nil
}

func closeThread(p *Project, slug string, force bool) error {
	t, err := p.thread(slug)
	if err != nil {
		return err
	}
	live, err := liveSessions()
	if err != nil {
		return err
	}
	s, ok := live[t.SessionID]
	if !ok {
		return fmt.Errorf("thread %q isn't running", slug)
	}
	if s.Status != stateIdle && !force {
		return fmt.Errorf("thread %q is %s; use --force to close it anyway", slug, stateOf(live, t.SessionID))
	}
	tab, err := findTab(t.SessionID)
	if err != nil {
		return err
	}
	return closeTab(tab)
}

func closeTab(tab Tab) error {
	_, err := cmux("close-surface", "--surface", tab.Surface, "--workspace", tab.Workspace, "--force")
	return err
}
