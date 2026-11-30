package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gravadigital/jiku-github-sync/internal/checkconfig"
	"github.com/gravadigital/jiku-github-sync/internal/engine"
	"github.com/gravadigital/jiku-github-sync/internal/github"
	"github.com/gravadigital/jiku-github-sync/internal/jiku"
	"github.com/gravadigital/jiku-github-sync/internal/mapping"
	"github.com/gravadigital/jiku-github-sync/internal/state"
)

// GitHub is what the worker needs from GitHub: the engine's calls plus polling, the
// configuration check and the initial sync.
type GitHub interface {
	engine.GitHub
	ListRepoComments(ctx context.Context, repo string, since time.Time) ([]*github.Comment, error)
	ListItems(ctx context.Context, projectID string) ([]*github.Item, error)
	GetRepo(ctx context.Context, repo string) (*github.Repo, error)
	OrgIssueTypes(ctx context.Context, org string) ([]string, error)
	ListLabels(ctx context.Context, repo string) ([]string, error)
	IssueParents(ctx context.Context, repo string) ([]github.IssueParent, error)
	ListSubIssues(ctx context.Context, repo string, number int) ([]*github.Issue, error)
}

// Events is Jiku's event stream; Run blocks, calling handle for each requirement or task event.
type Events interface {
	Run(ctx context.Context, handle func(Event)) error
}

// Event is the part of a Jiku event the worker needs.
type Event struct {
	ID           string
	Type         string
	ReqID        int64
	TaskID       int64 // a task event when set
	ProjectID    int64
	ActorID      string
	BecamePublic bool
}

// Options configures a Worker.
type Options struct {
	Engine *engine.Engine
	// GitHubFor returns the GitHub client of a project's credentials.
	GitHubFor         func(*mapping.Project) GitHub
	Jiku              jiku.API
	Store             *state.Store
	Events            Events // nil: no event stream (polling and reconciliation only)
	Logger            *slog.Logger
	PollInterval      time.Duration
	ReconcileInterval time.Duration
	MappingFile       string
	ConfigReload      time.Duration
	// OnReload is called with a new, valid mapping before it is applied (to load its
	// credentials); an error keeps the previous mapping.
	OnReload func(*mapping.File) error
	// WriteInterval is SYNC_WRITE_INTERVAL, for the initial sync's estimate.
	WriteInterval time.Duration
	// VerifyAfterReconcile logs a verification of every project after each reconciliation.
	VerifyAfterReconcile bool
}

// Worker runs everything.
type Worker struct {
	o     Options
	q     *Queue
	log   *slog.Logger
	items sync.Map // project item id -> hash of its values
	// parents holds each open issue's parent as last seen ("" without one): linking a sub-issue
	// does not touch updated_at, so this is how a poll sees it.
	parents sync.Map
	// verifying holds the projects whose verification is running.
	verifying sync.Map

	lastPollOK  atomic.Int64 // unix seconds
	lastEventOK atomic.Int64
	synced      atomic.Int64
	failed      atomic.Int64
}

// New builds a Worker.
func New(o Options) *Worker {
	w := &Worker{o: o, q: NewQueue(10000), log: o.Logger}
	if w.log == nil {
		w.log = slog.Default()
	}
	return w
}

// Enqueue adds something that just changed (Jiku events, webhooks, polls): it goes before any
// background work.
func (w *Worker) Enqueue(k Key) {
	if !w.q.Push(k) {
		w.log.Warn("queue full: dropping a trigger (the reconciliation will catch up)", "key", k.id())
	}
}

// enqueueBackground adds background work (reconciliation, verification, initial sync).
func (w *Worker) enqueueBackground(k Key) {
	if !w.q.PushBackground(k) {
		w.log.Warn("queue full: dropping background work (the next reconciliation will retry)", "key", k.id())
	}
}

// Ready reports whether GitHub was polled recently.
func (w *Worker) Ready(context.Context) error {
	last := w.lastPollOK.Load()
	if last == 0 {
		return errors.New("first GitHub poll not done yet")
	}
	if age := time.Since(time.Unix(last, 0)); age > 3*w.o.PollInterval+time.Minute {
		return fmt.Errorf("last successful GitHub poll %s ago", age.Round(time.Second))
	}
	return nil
}

// Stats is a snapshot of counters, for logs and tests.
func (w *Worker) Stats() (queued int, synced, failed int64) {
	return w.q.Len(), w.synced.Load(), w.failed.Load()
}

// Run starts every loop and blocks until ctx is done.
func (w *Worker) Run(ctx context.Context) error {
	w.startProjects(ctx)
	var wg sync.WaitGroup
	loops := []func(context.Context){w.processLoop, w.pollLoop, w.reconcileLoop, w.reloadLoop}
	if w.o.Events != nil {
		loops = append(loops, w.eventsLoop)
	}
	for _, f := range loops {
		wg.Add(1)
		go func(f func(context.Context)) {
			defer wg.Done()
			f(ctx)
		}(f)
	}
	wg.Wait()
	return nil
}

func (w *Worker) startProjects(ctx context.Context) {
	for _, p := range w.o.Engine.Config().Projects {
		started, err := w.o.Engine.EnsureStarted(ctx, p.JikuProject)
		if err != nil {
			w.log.Error("project state", "project", p.JikuProject, "error", err)
			continue
		}
		w.log.Info("watching project", "project", p.JikuProject, "repos", p.Repos, "githubProject", p.GithubProjectRef, "githubProjectId", p.GithubProject, "since", started)
		for _, r := range p.Repos {
			repo, err := w.o.GitHubFor(p).GetRepo(ctx, r)
			if err != nil {
				w.log.Error("cannot read a mapped repo", "repo", r, "error", err)
				continue
			}
			if repo.Visibility == "public" {
				// R10: in a public repo anybody's issue becomes a public requirement.
				w.log.Warn("mapped repo is PUBLIC: any GitHub user can create public requirements in Jiku", "repo", r)
			}
		}
		w.checkConfig(ctx, p)
		if p.InitialSyncMode() != mapping.InitialSyncOff {
			w.enqueueBackground(Key{Kind: InitialSync, Project: p.JikuProject})
		}
		if p.TasksEnabled() {
			tstarted, err := w.o.Engine.EnsureTasksStarted(ctx, p.JikuProject)
			if err != nil {
				w.log.Error("project state", "project", p.JikuProject, "error", err)
				continue
			}
			w.log.Info("syncing tasks", "project", p.JikuProject, "since", tstarted)
			if p.TaskInitialSyncMode() != mapping.InitialSyncOff {
				// Queued after the requirements' initial sync: it needs their pairs.
				w.enqueueBackground(Key{Kind: TaskInitialSync, Project: p.JikuProject})
			}
		}
	}
}

// checkConfig logs the comparison of the mapping with the real GitHub side (what the
// check-config command prints), on startup and on every reload of the mapping.
func (w *Worker) checkConfig(ctx context.Context, p *mapping.Project) {
	errs, warns := 0, 0
	for _, f := range checkconfig.Run(ctx, w.o.GitHubFor(p), &mapping.File{Projects: []*mapping.Project{p}}, p.JikuProject) {
		switch f.Level {
		case checkconfig.Error:
			errs++
			w.log.Error("mapping check", "project", p.JikuProject, "finding", f.Msg)
		case checkconfig.Warn:
			warns++
			w.log.Warn("mapping check", "project", p.JikuProject, "finding", f.Msg)
		default:
			w.log.Debug("mapping check", "project", p.JikuProject, "finding", f.Msg)
		}
	}
	w.log.Info("mapping checked", "project", p.JikuProject, "errors", errs, "warnings", warns)
}

func (w *Worker) processLoop(ctx context.Context) {
	for {
		k, ok := w.q.Pop()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-w.q.Signal():
				continue
			case <-time.After(time.Second):
				continue
			}
		}
		var err error
		switch k.Kind {
		case Requirement:
			err = w.o.Engine.HandleRequirement(ctx, k.ReqID, k.BecamePublic)
		case Issue:
			err = w.o.Engine.HandleIssue(ctx, k.Repo, k.Number)
		case IssueNode:
			err = w.o.Engine.HandleIssueNode(ctx, k.Project, k.Node)
		case Task:
			err = w.o.Engine.HandleTask(ctx, k.TaskID, k.BecamePublic)
		case InitialSync:
			err = w.initialSync(ctx, k.Project)
		case TaskInitialSync:
			err = w.taskInitialSync(ctx, k.Project)
		case Verify:
			// Verification only reads, and reads every pair: it runs apart so the queue keeps
			// serving changes meanwhile (one at a time per project).
			if _, running := w.verifying.LoadOrStore(k.Project, true); !running {
				go func(project int64) {
					defer w.verifying.Delete(project)
					if err := w.verify(ctx, project); err != nil && ctx.Err() == nil {
						w.log.Error("verification failed", "project", project, "error", err)
					}
				}(k.Project)
			}
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			w.failed.Add(1)
			w.log.Error("sync failed (retried on the next reconciliation)", "key", k.id(), "error", err)
			continue
		}
		w.synced.Add(1)
	}
}

func (w *Worker) every(ctx context.Context, d time.Duration, f func(context.Context)) {
	f(ctx)
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			f(ctx)
		}
	}
}

func (w *Worker) pollLoop(ctx context.Context) {
	w.every(ctx, w.o.PollInterval, func(ctx context.Context) {
		if err := w.PollOnce(ctx); err != nil && ctx.Err() == nil {
			w.log.Error("github poll failed", "error", err)
			return
		}
		w.lastPollOK.Store(time.Now().Unix())
	})
}

// PollOnce reads what changed on GitHub since the cursors and queues it.
func (w *Worker) PollOnce(ctx context.Context) error {
	var errs []error
	for _, p := range w.o.Engine.Config().Projects {
		if err := w.pollProject(ctx, p); err != nil {
			errs = append(errs, fmt.Errorf("project %d: %w", p.JikuProject, err))
		}
	}
	return errors.Join(errs...)
}

// cursorSkew re-reads a little before the cursor: GitHub's `since` has second resolution and
// updates can land out of order.
const cursorSkew = 5 * time.Second

func (w *Worker) pollProject(ctx context.Context, p *mapping.Project) error {
	ps, err := w.o.Store.Project(ctx, p.JikuProject)
	if err != nil {
		return err
	}
	gh := w.o.GitHubFor(p)
	issueCur := map[string]time.Time{}
	commentCur := map[string]time.Time{}
	for _, repo := range p.Repos {
		since := ps.IssueCursor[repo]
		if since.IsZero() {
			since = ps.StartedAt.Add(-time.Minute)
		}
		issues, err := gh.ListIssues(ctx, repo, since.Add(-cursorSkew), "all")
		if err != nil {
			return err
		}
		maxAt := since
		for _, is := range issues {
			w.Enqueue(Key{Kind: Issue, Repo: is.Repo, Number: is.Number})
			if is.UpdatedAt.After(maxAt) {
				maxAt = is.UpdatedAt
			}
		}
		issueCur[repo] = maxAt

		csince := ps.CommentCursor[repo]
		if csince.IsZero() {
			csince = ps.StartedAt.Add(-time.Minute)
		}
		comments, err := gh.ListRepoComments(ctx, repo, csince.Add(-cursorSkew))
		if err != nil {
			return err
		}
		cmax := csince
		for _, c := range comments {
			if c.IssueNum > 0 {
				w.Enqueue(Key{Kind: Issue, Repo: repo, Number: c.IssueNum})
			}
			if c.UpdatedAt.After(cmax) {
				cmax = c.UpdatedAt
			}
		}
		commentCur[repo] = cmax

		if p.TasksEnabled() {
			if err := w.sweepParents(ctx, gh, p, repo); err != nil {
				return err
			}
		}
	}
	// Project fields do not touch the issue's updated_at: compare each item's values instead.
	if p.GithubProject != "" {
		items, err := gh.ListItems(ctx, p.GithubProject)
		if err != nil {
			return err
		}
		for _, it := range items {
			h := valuesHash(it.Values)
			prev, seen := w.items.Load(it.ID)
			if !seen || prev.(string) != h {
				w.items.Store(it.ID, h)
				k := Key{Kind: IssueNode, Node: it.ContentNodeID, Project: p.JikuProject}
				if seen {
					w.Enqueue(k) // it changed since the last poll
				} else {
					w.enqueueBackground(k) // first sight after a start: nothing says it changed
				}
			}
		}
	}
	return w.o.Store.UpdateProject(ctx, p.JikuProject, func(s *state.ProjectState) {
		if s.IssueCursor == nil {
			s.IssueCursor = map[string]time.Time{}
		}
		if s.CommentCursor == nil {
			s.CommentCursor = map[string]time.Time{}
		}
		for k, v := range issueCur {
			s.IssueCursor[k] = v
		}
		for k, v := range commentCur {
			s.CommentCursor[k] = v
		}
	})
}

// sweepParents queues the open issues whose parent changed since the last poll.
func (w *Worker) sweepParents(ctx context.Context, gh GitHub, p *mapping.Project, repo string) error {
	list, err := gh.IssueParents(ctx, repo)
	if err != nil {
		return fmt.Errorf("%s: parents: %w", repo, err)
	}
	for _, ip := range list {
		prev, seen := w.parents.Load(ip.NodeID)
		if seen && prev.(string) == ip.Parent {
			continue
		}
		w.parents.Store(ip.NodeID, ip.Parent)
		k := Key{Kind: IssueNode, Node: ip.NodeID, Project: p.JikuProject}
		switch {
		case seen:
			w.Enqueue(k) // its parent changed since the last poll
		case ip.Parent != "":
			w.enqueueBackground(k) // first sight after a start: checked once
		}
	}
	return nil
}

func valuesHash(v map[string]github.FieldValue) string {
	ks := make([]string, 0, len(v))
	for k := range v {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	h := sha256.New()
	for _, k := range ks {
		fmt.Fprintf(h, "%s=%s;", k, v[k].Option)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func (w *Worker) reconcileLoop(ctx context.Context) {
	w.every(ctx, w.o.ReconcileInterval, func(ctx context.Context) {
		if err := w.ReconcileOnce(ctx); err != nil && ctx.Err() == nil {
			w.log.Error("reconciliation failed", "error", err)
		}
	})
}

// ReconcileOnce queues every linked pair and every public requirement born after the project
// started that has no issue yet: whatever a lost event or poll missed is caught here.
func (w *Worker) ReconcileOnce(ctx context.Context) error {
	w.o.Engine.InvalidateSchemas()
	var errs []error
	n := 0
	for _, p := range w.o.Engine.Config().Projects {
		ps, err := w.o.Store.Project(ctx, p.JikuProject)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		linked := map[int64]bool{}
		for _, id := range ps.Links {
			linked[id] = true
			w.enqueueBackground(Key{Kind: Requirement, ReqID: id})
			n++
		}
		// Public requirements without a pair. Before the initial sync, what existed before the
		// project was mapped is the initial sync's job, so only newer ones count. After it, an
		// older one without a pair that is open became public (or was reopened) while its event
		// was missed (the connector down, a restart), and goes like one that just became public;
		// older closed ones stay out, as the initial sync left them.
		filter := map[string]any{"visibilityLevel": "public"}
		if ps.InitialSyncAt.IsZero() {
			filter["createdAt"] = map[string]any{"gte": ps.StartedAt.UTC().Format(time.RFC3339)}
		}
		reqs, err := w.o.Jiku.ListRequirements(ctx, p.JikuProject, filter)
		if err != nil {
			errs = append(errs, fmt.Errorf("project %d: %w", p.JikuProject, err))
			continue
		}
		for _, r := range reqs {
			older := r.CreatedAt.Before(ps.StartedAt)
			if linked[r.ID] || (older && (r.State == "resuelto" || r.State == "cancelado")) {
				continue
			}
			w.enqueueBackground(Key{Kind: Requirement, ReqID: r.ID, BecamePublic: older})
			n++
		}
		if p.TasksEnabled() {
			m, err := w.reconcileTasks(ctx, p, ps, linked)
			n += m
			if err != nil {
				errs = append(errs, fmt.Errorf("project %d tasks: %w", p.JikuProject, err))
			}
		}
	}
	w.log.Info("reconciliation queued", "items", n)
	if w.o.VerifyAfterReconcile {
		// Queued after the pairs: it runs once they have been synced.
		for _, p := range w.o.Engine.Config().Projects {
			w.enqueueBackground(Key{Kind: Verify, Project: p.JikuProject})
		}
	}
	return errors.Join(errs...)
}

// reconcileTasks queues every task pair and every public task of a synced requirement that has no
// pair (the engine decides whether it qualifies).
func (w *Worker) reconcileTasks(ctx context.Context, p *mapping.Project, ps *state.ProjectState, reqLinked map[int64]bool) (int, error) {
	n := 0
	linked := map[int64]bool{}
	for _, id := range ps.TaskLinks {
		linked[id] = true
		w.enqueueBackground(Key{Kind: Task, TaskID: id})
		n++
	}
	tasks, err := w.o.Jiku.ListTasks(ctx, p.JikuProject, map[string]any{"visibilityLevel": "public"})
	if err != nil {
		return n, err
	}
	for _, t := range tasks {
		if linked[t.ID] || t.Req() == 0 || !reqLinked[t.Req()] {
			continue
		}
		w.enqueueBackground(Key{Kind: Task, TaskID: t.ID})
		n++
	}
	return n, nil
}

func (w *Worker) eventsLoop(ctx context.Context) {
	self := w.o.Jiku.SelfID()
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		err := w.o.Events.Run(ctx, func(ev Event) {
			w.lastEventOK.Store(time.Now().Unix())
			if ev.ActorID == self && !ev.BecamePublic {
				return // the connector's own writes
			}
			p := w.o.Engine.Config().Project(ev.ProjectID)
			if p == nil {
				return
			}
			if ev.TaskID != 0 {
				if p.TasksEnabled() {
					w.Enqueue(Key{Kind: Task, TaskID: ev.TaskID, BecamePublic: ev.BecamePublic})
				}
				return
			}
			w.Enqueue(Key{Kind: Requirement, ReqID: ev.ReqID, BecamePublic: ev.BecamePublic})
		})
		if ctx.Err() != nil {
			return
		}
		w.log.Error("jiku event stream stopped; reconnecting", "error", err, "in", backoff.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < time.Minute {
			backoff *= 2
		}
	}
}

func (w *Worker) reloadLoop(ctx context.Context) {
	if w.o.MappingFile == "" || w.o.ConfigReload <= 0 {
		return
	}
	var lastMod time.Time
	if fi, err := os.Stat(w.o.MappingFile); err == nil {
		lastMod = fi.ModTime()
	}
	t := time.NewTicker(w.o.ConfigReload)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		fi, err := os.Stat(w.o.MappingFile)
		if err != nil || !fi.ModTime().After(lastMod) {
			continue
		}
		lastMod = fi.ModTime()
		f, err := mapping.Load(w.o.MappingFile)
		if err != nil {
			w.log.Error("mapping file changed but is invalid: keeping the previous one", "error", err)
			continue
		}
		if w.o.OnReload != nil {
			if err := w.o.OnReload(f); err != nil {
				w.log.Error("mapping changed but cannot be applied (credentials, or its GitHub Projects cannot be resolved): keeping the previous mapping", "error", err)
				continue
			}
		}
		w.o.Engine.SetConfig(f)
		w.log.Info("mapping reloaded", "projects", len(f.Projects))
		w.startProjects(ctx)
		w.items.Range(func(k, _ any) bool { w.items.Delete(k); return true })
		w.parents.Range(func(k, _ any) bool { w.parents.Delete(k); return true })
	}
}
