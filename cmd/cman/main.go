// Command cman opens, tracks and finds the Claude sessions ("threads") that a
// claude-man manager session delegates work to.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const usage = `usage: cman <command> [arguments]

  init  <project> --goal <text> [--repo <path>]...
  open  <slug> --project <p> --cwd <path> [--title <text>] [--worktree] [--verbatim]
  open  <slug> --project <p> --resume
  attach <slug> --project <p> --session <session-id> [--title <text>]
  detach <slug|session-id> [--project <p>]
  wait  <slug> --project <p> [--since <ms>] [--timeout <seconds>]
  list  --project <p> [--all] [--done] [--claim]
  find  <query> --project <p> [--all]
  read  <slug|session-id> [--project <p>] [--last <n>]
  focus <slug|session-id> [--project <p>]
  close <slug> --project <p> [--force]
  done  <slug|session-id> [--project <p>] --check
  done  <slug|session-id> [--project <p>] [--note <text>]... [--force]
  remove-worktree <slug> --project <p> --path <path>
  panel --session <session-id>
  rebind --from <session-id> [--to <session-id>] [--project <p>] [--slug <slug>]
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Print(usage)
			return
		}
		fmt.Fprintln(os.Stderr, "cman: "+err.Error())
		os.Exit(1)
	}
}

type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// parse reads flags placed before, between or after positional arguments,
// which the flag package alone does not allow.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		return flag.ErrHelp
	}
	cmd := args[0]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	project := new(string)
	if cmd != "init" {
		fs.StringVar(project, "project", "", "")
	}
	one := func(what string) (string, error) {
		pos, err := parse(fs, args[1:])
		if err != nil {
			return "", err
		}
		if len(pos) != 1 {
			return "", fmt.Errorf("%s needs exactly one %s", cmd, what)
		}
		return pos[0], nil
	}

	switch cmd {
	case "init":
		goal := fs.String("goal", "", "")
		var repos stringList
		fs.Var(&repos, "repo", "")
		name, err := one("project name")
		if err != nil {
			return err
		}
		p, err := createProject(name, *goal, repos)
		if err != nil {
			return err
		}
		if err := p.setManager(); err != nil {
			return err
		}
		return printJSON(out, map[string]string{"project": p.Name, "path": p.Dir})

	case "open":
		o := openOptions{}
		fs.StringVar(&o.Cwd, "cwd", "", "")
		fs.StringVar(&o.Title, "title", "", "")
		fs.BoolVar(&o.Worktree, "worktree", false, "")
		fs.BoolVar(&o.Verbatim, "verbatim", false, "")
		resume := fs.Bool("resume", false, "")
		slug, err := one("slug")
		if err != nil {
			return err
		}
		p, err := loadProject(*project)
		if err != nil {
			return err
		}
		if err := p.setManager(); err != nil {
			return err
		}
		var res *openResult
		if *resume {
			if o != (openOptions{}) {
				return errors.New("--resume can't be combined with --cwd, --title, --worktree or --verbatim")
			}
			res, err = resumeThread(p, slug)
		} else {
			res, err = openThread(p, slug, o)
		}
		if err != nil {
			return err
		}
		return printJSON(out, res)

	case "attach":
		session := fs.String("session", "", "")
		title := fs.String("title", "", "")
		slug, err := one("slug")
		if err != nil {
			return err
		}
		p, err := loadProject(*project)
		if err != nil {
			return err
		}
		res, err := attachSession(p, slug, *session, *title)
		if err != nil {
			return err
		}
		return printJSON(out, res)

	case "detach":
		target, err := one("slug or session ID")
		if err != nil {
			return err
		}
		t, p, err := detachSession(*project, target)
		if err != nil {
			return err
		}
		return printJSON(out, map[string]string{"project": p.Name, "slug": t.Slug, "title": t.Title, "session_id": t.SessionID})

	case "wait":
		since := fs.Int64("since", time.Now().UnixMilli(), "")
		timeout := fs.Int("timeout", 6*60*60, "")
		slug, err := one("slug")
		if err != nil {
			return err
		}
		p, err := loadProject(*project)
		if err != nil {
			return err
		}
		if err := p.setManager(); err != nil {
			return err
		}
		res, err := waitThread(p, slug, *since, time.Duration(*timeout)*time.Second)
		if err != nil {
			return err
		}
		return printJSON(out, res)

	case "list", "find":
		all := fs.Bool("all", false, "")
		claim, done := new(bool), new(bool)
		if cmd == "list" {
			fs.BoolVar(claim, "claim", false, "")
			fs.BoolVar(done, "done", false, "")
		}
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		p, err := loadProject(*project)
		if err != nil {
			return err
		}
		if cmd == "list" {
			if len(pos) != 0 {
				return errors.New("list takes no arguments besides flags")
			}
			// Listing is also how an outside session looks in, so without
			// --claim it doesn't take the role from a running manager.
			live, err := liveSessions()
			if err != nil {
				return err
			}
			if _, ok := live[p.manager()]; !ok || *claim {
				if err := p.setManager(); err != nil {
					return err
				}
			}
			rows, err := listThreads(p, *all, *done)
			if err != nil {
				return err
			}
			return printJSON(out, rows)
		}
		query := strings.TrimSpace(strings.Join(pos, " "))
		if query == "" {
			return errors.New("find needs a query")
		}
		hits, err := find(p, query, *all)
		if err != nil {
			return err
		}
		return printJSON(out, hits)

	case "read":
		last := fs.Int("last", 20, "")
		target, err := one("slug or session ID")
		if err != nil {
			return err
		}
		if *last < 1 {
			return errors.New("--last must be at least 1")
		}
		id, err := resolveSession(*project, target)
		if err != nil {
			return err
		}
		return readConversation(out, id, *last)

	case "focus":
		target, err := one("slug or session ID")
		if err != nil {
			return err
		}
		id, err := resolveSession(*project, target)
		if err != nil {
			return err
		}
		res, err := focusSession(id)
		if err != nil {
			return err
		}
		return printJSON(out, res)

	case "panel":
		session := fs.String("session", "", "")
		if pos, err := parse(fs, args[1:]); err != nil {
			return err
		} else if len(pos) != 0 || !uuidRE.MatchString(*session) {
			return errors.New("panel needs --session <session-id>")
		}
		res, err := panel(*session)
		if err != nil {
			return err
		}
		return printJSON(out, res)

	case "rebind":
		from := fs.String("from", "", "")
		to := fs.String("to", "", "")
		slug := fs.String("slug", "", "")
		if pos, err := parse(fs, args[1:]); err != nil {
			return err
		} else if len(pos) != 0 || !uuidRE.MatchString(*from) || *to != "" && !uuidRE.MatchString(*to) {
			return errors.New("rebind needs --from <session-id>, and --to must be a session ID too")
		}
		res, err := rebind(*from, *to, *project, *slug)
		if err != nil {
			return err
		}
		return printJSON(out, res)

	case "done":
		check := fs.Bool("check", false, "")
		force := fs.Bool("force", false, "")
		var notes stringList
		fs.Var(&notes, "note", "")
		target, err := one("slug or session ID")
		if err != nil {
			return err
		}
		p, t, err := findThread(*project, target)
		if err != nil {
			return err
		}
		if *check {
			if *force || len(notes) > 0 {
				return errors.New("--check changes nothing, so it can't be combined with --note or --force")
			}
			res, err := checkDone(p, t)
			if err != nil {
				return err
			}
			return printJSON(out, res)
		}
		if err := finishThread(p, t, notes, *force); err != nil {
			return err
		}
		return printJSON(out, map[string]string{"project": p.Name, "slug": t.Slug, "state": stateDone})

	case "remove-worktree":
		path := fs.String("path", "", "")
		slug, err := one("slug")
		if err != nil {
			return err
		}
		if *path == "" {
			return errors.New("remove-worktree needs --path")
		}
		p, err := loadProject(*project)
		if err != nil {
			return err
		}
		t, err := p.thread(slug)
		if err != nil {
			return err
		}
		w, err := removeWorktree(t, *path)
		if err != nil {
			return err
		}
		return printJSON(out, map[string]string{"removed": w.Path, "branch_kept": w.Branch})

	case "close":
		force := fs.Bool("force", false, "")
		slug, err := one("slug")
		if err != nil {
			return err
		}
		p, err := loadProject(*project)
		if err != nil {
			return err
		}
		if err := closeThread(p, slug, *force); err != nil {
			return err
		}
		return printJSON(out, map[string]string{"slug": slug, "state": stateClosed})
	}
	return fmt.Errorf("unknown command %q; run cman --help", cmd)
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
