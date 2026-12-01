package engine

import (
	"testing"

	"github.com/gravadigital/jiku-github-sync/internal/github"
)

// A parent and its sub-issues are new and the poll sees a sub-issue first (the parent was edited
// after it): the parent is imported first and the sub-issue becomes its task.
func TestSubIssueSeenBeforeItsNewParentBecomesItsTask(t *testing.T) {
	h := newTaskHarness(t, taskConfig)
	parent := h.gh.newIssue("acme/web", "Pedido", "x", "client")
	sub := h.gh.newIssue("acme/web", "Parte", "y", "client")
	h.gh.setParent(sub.NodeID, parent, "client")
	h.gh.edit(parent.NodeID, func(i *github.Issue) { i.Body = "x, editado" })

	h.syncIssue(sub)
	h.syncIssue(parent)

	pl, err := h.st.LinkByIssue(h.ctx, parent.NodeID)
	if err != nil {
		t.Fatalf("the parent must be a requirement: %v", err)
	}
	tl, err := h.st.TaskLinkByIssue(h.ctx, sub.NodeID)
	if err != nil {
		t.Fatalf("the sub-issue must be a task: %v", err)
	}
	if tl.ReqID != pl.ReqID || h.task(tl.TaskID).Req() != pl.ReqID {
		t.Fatalf("the task must be in the parent's requirement: %+v", tl)
	}
	if _, err := h.st.LinkByIssue(h.ctx, sub.NodeID); err == nil {
		t.Fatal("the sub-issue must not be a requirement")
	}
	if n := len(h.jk.reqs); n != 1 {
		t.Fatalf("one requirement only (the parent), got %d", n)
	}
	h.quiet(pl.ReqID)
	h.quietTask(tl.TaskID)
}

// With an importFilter: the sub-issue meets it, its parent does not. The parent stays out and the
// sub-issue is a requirement of its own.
func TestSubIssueOfAParentLeftOutByTheFilterIsARequirement(t *testing.T) {
	h := newTaskHarness(t, filterConfig)
	parent := h.gh.newIssue("acme/web", "Pedido sin label", "x", "client")
	sub := h.gh.newIssue("acme/web", "Parte con label", "y", "client")
	h.gh.setParent(sub.NodeID, parent, "client")
	h.gh.edit(sub.NodeID, func(i *github.Issue) { i.Labels = []string{"jiku"} })

	h.syncIssue(sub)
	h.syncIssue(parent)

	if _, err := h.st.LinkByIssue(h.ctx, parent.NodeID); err == nil {
		t.Fatal("the parent does not meet the filter: it stays out")
	}
	if _, err := h.st.LinkByIssue(h.ctx, sub.NodeID); err != nil {
		t.Fatalf("the sub-issue must be a requirement of its own: %v", err)
	}
}

// Both meet the filter and the sub-issue is seen first: it is a task of the parent's requirement.
func TestFilteredSubIssueSeenBeforeItsParentBecomesItsTask(t *testing.T) {
	h := newTaskHarness(t, filterConfig)
	parent := h.gh.newIssue("acme/web", "Pedido", "x", "client")
	sub := h.gh.newIssue("acme/web", "Parte", "y", "client")
	h.gh.setParent(sub.NodeID, parent, "client")
	h.gh.edit(sub.NodeID, func(i *github.Issue) { i.Labels = []string{"jiku"} })
	h.gh.edit(parent.NodeID, func(i *github.Issue) { i.Labels = []string{"jiku"} })

	h.syncIssue(sub)

	pl, err := h.st.LinkByIssue(h.ctx, parent.NodeID)
	if err != nil {
		t.Fatalf("the parent must be imported first: %v", err)
	}
	if tl, err := h.st.TaskLinkByIssue(h.ctx, sub.NodeID); err != nil || tl.ReqID != pl.ReqID {
		t.Fatalf("the sub-issue must be the parent's task: %+v %v", tl, err)
	}
}

// A parent that existed before the connector started watching is the initial sync's job: the
// new sub-issue goes on as before (a requirement).
func TestSubIssueOfAnOldUnsyncedParentStaysARequirement(t *testing.T) {
	h := newTaskHarness(t, taskConfig)
	parent := h.gh.newIssue("acme/web", "Viejo", "x", "client")
	h.gh.edit(parent.NodeID, func(i *github.Issue) { i.CreatedAt = i.CreatedAt.AddDate(0, 0, -30) })
	sub := h.gh.newIssue("acme/web", "Parte", "y", "client")
	h.gh.setParent(sub.NodeID, parent, "client")

	h.syncIssue(sub)
	if _, err := h.st.LinkByIssue(h.ctx, parent.NodeID); err == nil {
		t.Fatal("an old parent is not imported by a sub-issue")
	}
	if _, err := h.st.LinkByIssue(h.ctx, sub.NodeID); err != nil {
		t.Fatalf("the sub-issue goes on as a requirement: %v", err)
	}
}
