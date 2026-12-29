package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

var (
	nameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	uuidRE = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

// Project is a folder under ~/.claude-man/projects.
type Project struct {
	Name string
	Dir  string
}

// Thread is what is saved about a thread. Live state and tab IDs are looked
// up each time instead, so they can't go stale.
type Thread struct {
	Slug      string     `json:"slug"`
	Title     string     `json:"title"`
	SessionID string     `json:"session_id"`
	Cwd       string     `json:"cwd"`
	Worktree  bool       `json:"worktree"`
	Created   time.Time  `json:"created"`
	Past      []string   `json:"past_sessions,omitempty"` // before each /cman:clear, oldest first
	Done      *time.Time `json:"done,omitempty"`          // when it was finished and archived
}

func homePath(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallback)
}

func checkName(kind, name string) error {
	if len(name) > 60 || !nameRE.MatchString(name) {
		return fmt.Errorf("invalid %s %q: use a-z, 0-9 and single dashes, up to 60 characters", kind, name)
	}
	return nil
}

func projectDir(name string) string {
	return filepath.Join(homePath("CMAN_HOME", ".claude-man"), "projects", name)
}

func createProject(name, goal string, repos []string) (*Project, error) {
	if err := checkName("project name", name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(goal) == "" {
		return nil, errors.New("init needs --goal")
	}
	var md strings.Builder
	fmt.Fprintf(&md, "# %s\n\n## Goal\n\n%s\n\n## Standing instructions\n\n## Repos\n\n", name, goal)
	for _, r := range repos {
		abs, err := existingDir(r)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&md, "- %s\n", abs)
	}
	p := &Project{Name: name, Dir: projectDir(name)}
	if err := os.MkdirAll(filepath.Dir(p.Dir), 0o700); err != nil {
		return nil, err
	}
	if err := os.Mkdir(p.Dir, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("project %q already exists at %s", name, p.Dir)
		}
		return nil, err
	}
	for file, text := range map[string]string{
		"project.md":   md.String(),
		"notes.md":     "# Notes\n",
		"threads.json": "[]\n",
	} {
		if err := os.WriteFile(filepath.Join(p.Dir, file), []byte(text), 0o600); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func loadProject(name string) (*Project, error) {
	if name == "" {
		return nil, errors.New("--project is required")
	}
	if err := checkName("project name", name); err != nil {
		return nil, err
	}
	p := &Project{Name: name, Dir: projectDir(name)}
	if _, err := os.Stat(filepath.Join(p.Dir, "threads.json")); err != nil {
		return nil, fmt.Errorf("no project %q at %s; create it with cman init", name, p.Dir)
	}
	return p, nil
}

func (p *Project) notes() string                { return filepath.Join(p.Dir, "notes.md") }
func (p *Project) threadDir(slug string) string { return filepath.Join(p.Dir, "threads", slug) }
func (p *Project) brief(slug string) string     { return filepath.Join(p.threadDir(slug), "brief.md") }
func (p *Project) result(slug string) string    { return filepath.Join(p.threadDir(slug), "result.md") }

// address is the session name, which is also its SendMessage address.
func (p *Project) address(slug string) string { return p.Name + "-" + slug }

func (p *Project) threads() ([]Thread, error) {
	path := filepath.Join(p.Dir, "threads.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ts []Thread
	if err := json.Unmarshal(data, &ts); err != nil {
		return nil, fmt.Errorf("%s is not valid: %w", path, err)
	}
	return ts, nil
}

func (p *Project) thread(slug string) (*Thread, error) {
	ts, err := p.threads()
	if err != nil {
		return nil, err
	}
	for i := range ts {
		if ts[i].Slug == slug {
			return &ts[i], nil
		}
	}
	return nil, fmt.Errorf("no thread %q in project %q", slug, p.Name)
}

// update changes threads.json under a lock, replacing the file in one step.
func (p *Project) update(change func([]Thread) ([]Thread, error)) error {
	lock, err := os.OpenFile(filepath.Join(p.Dir, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close() // also releases the lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	ts, err := p.threads()
	if err != nil {
		return err
	}
	if ts, err = change(ts); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ts, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(p.Dir, "threads.json.tmp")
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(p.Dir, "threads.json"))
}

func (p *Project) add(t Thread) error {
	return p.update(func(ts []Thread) ([]Thread, error) {
		for _, old := range ts {
			if old.Slug == t.Slug {
				return nil, fmt.Errorf("thread %q already exists; use another slug, or open it with --resume", t.Slug)
			}
			if old.SessionID == t.SessionID {
				return nil, fmt.Errorf("session %s is already thread %q", t.SessionID, old.Slug)
			}
		}
		return append(ts, t), nil
	})
}

func (p *Project) remove(sessionID string) error {
	return p.update(func(ts []Thread) ([]Thread, error) {
		kept := []Thread{}
		for _, t := range ts {
			if t.SessionID != sessionID {
				kept = append(kept, t)
			}
		}
		return kept, nil
	})
}

func existingDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not an existing folder", abs)
	}
	return abs, nil
}
