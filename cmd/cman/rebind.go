package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type rebindResult struct {
	Role    string `json:"role"` // manager, thread or new
	Project string `json:"project"`
	Slug    string `json:"slug,omitempty"`
}

// rebind moves a tab's place in its project from one session to the next,
// after the tab was cleared. A tab without a place becomes a new thread of
// the named project. With no new session it only checks, so that nothing is
// cleared if this would fail.
func rebind(from, to, project, slug string) (*rebindResult, error) {
	p, ts, err := projectOf(from)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return rebindNew(to, project, slug)
	}
	if project != "" && project != p.Name || slug != "" {
		return nil, fmt.Errorf("this session already belongs to project %q and keeps its place there, so /cman:clear takes no arguments here", p.Name)
	}
	if p.manager() == from {
		res := &rebindResult{Role: "manager", Project: p.Name}
		if to == "" {
			return res, nil
		}
		return res, p.writeManager(to)
	}
	res := &rebindResult{Role: "thread", Project: p.Name}
	for _, t := range ts {
		if t.SessionID == from {
			res.Slug = t.Slug
		}
	}
	if to == "" {
		return res, nil
	}
	return res, p.update(func(ts []Thread) ([]Thread, error) {
		found := -1
		for i, t := range ts {
			switch t.SessionID {
			case to:
				return nil, fmt.Errorf("session %s is already thread %q", to, t.Slug)
			case from:
				found = i
			}
		}
		if found < 0 {
			return nil, fmt.Errorf("session %s is no longer in project %q", from, p.Name)
		}
		ts[found].Past = append(ts[found].Past, from)
		ts[found].SessionID = to
		return ts, nil
	})
}

func rebindNew(to, project, slug string) (*rebindResult, error) {
	if project == "" {
		dirs, _ := filepath.Glob(filepath.Join(projectDir("*"), "threads.json"))
		names := []string{}
		for _, d := range dirs {
			names = append(names, filepath.Base(filepath.Dir(d)))
		}
		if len(names) == 0 {
			return nil, errors.New("this session isn't in a project, and there are none yet; create one with /cman:manage <project>")
		}
		return nil, fmt.Errorf("this session isn't in a project. Name one: /cman:clear <project> [thread name]. Your projects: %s", strings.Join(names, ", "))
	}
	p, err := loadProject(project)
	if err != nil {
		return nil, err
	}
	ts, err := p.threads()
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, t := range ts {
		used[t.Slug] = true
	}
	if slug == "" {
		slug = "session"
		for n := 2; used[slug]; n++ {
			slug = fmt.Sprintf("session-%d", n)
		}
	}
	if err := checkName("thread name", slug); err != nil {
		return nil, err
	}
	if used[slug] {
		return nil, fmt.Errorf("project %q already has a thread %q; choose another name", project, slug)
	}
	res := &rebindResult{Role: "new", Project: project, Slug: slug}
	if to == "" {
		return res, nil
	}
	// The registry may still hold the tab's old session for a moment.
	for deadline := time.Now().Add(registerTimeout / 6); ; time.Sleep(pollEvery / 5) {
		live, err := liveSessions()
		if err != nil {
			return nil, err
		}
		if _, ok := live[to]; ok {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("session %s isn't running", to)
		}
	}
	_, err = attachSession(p, slug, to, "")
	return res, err
}
