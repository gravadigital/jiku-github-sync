package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/gravadigital/jiku-github-sync/internal/github"
	"github.com/gravadigital/jiku-github-sync/internal/text"
)

// Project 7 imports only the issues assigned to alice-dev or labelled "jiku", and labels what it
// creates; project 8 has neither.
var filterConfig = strings.Replace(taskConfig, `    tasks: { enabled: true, issueType: Task }`, `    tasks: { enabled: true, issueType: Task }
    importFilter: { assignees: [alice-dev], labels: [jiku] }
    issueLabels: [from-jiku, cliente]`, 1)

func (h *harness) requirementsCreated() int {
	return len(slices.DeleteFunc(h.jk.takeWrites(), func(s string) bool { return !strings.HasPrefix(s, "create requirement") }))
}

func TestImportFilterLeavesOutIssuesThatMeetNoCondition(t *testing.T) {
	h := newTaskHarness(t, filterConfig)
	plain := h.gh.newIssue("acme/api", "Sin etiqueta", "x", "client")
	h.syncIssue(plain)
	other := h.gh.newIssue("acme/web", "De otra persona", "x", "client")
	h.gh.edit(other.NodeID, func(i *github.Issue) { i.Assignees = []string{"bob-dev"}; i.Labels = []string{"bug"} })
	h.syncIssue(other)
	if n := h.requirementsCreated(); n != 0 {
		t.Fatalf("issues that meet no condition must not reach Jiku, %d requirements created", n)
	}

	byLabel := h.gh.newIssue("acme/api", "Con etiqueta", "x", "client")
	h.gh.edit(byLabel.NodeID, func(i *github.Issue) { i.Labels = []string{"JIKU"} })
	id := h.importIssue(byLabel)
	byAssignee := h.gh.newIssue("acme/web", "Asignado", "x", "client")
	h.gh.edit(byAssignee.NodeID, func(i *github.Issue) { i.Assignees = []string{"bob-dev", "Alice-Dev"} })
	h.importIssue(byAssignee)
	h.quiet(id)

	// Project 8 has no filter: everything comes in.
	h.importIssue(h.gh.newIssue("acme/plain", "Cualquiera", "x", "client"))
}

func TestIssueThatMeetsTheFilterLaterIsImported(t *testing.T) {
	h := newTaskHarness(t, filterConfig)
	is := h.gh.newIssue("acme/api", "Después", "x", "client")
	h.syncIssue(is)
	if n := h.requirementsCreated(); n != 0 {
		t.Fatal("not yet: it meets no condition")
	}
	h.gh.edit(is.NodeID, func(i *github.Issue) { i.Labels = []string{"jiku"} })
	id := h.importIssue(is)

	// The filter decides only what comes in: the pair keeps syncing without the label.
	h.gh.edit(is.NodeID, func(i *github.Issue) { i.Labels = nil; i.Title = "Después, renombrado" })
	h.syncIssue(is)
	if r, _ := h.jk.GetRequirement(h.ctx, id); r.Title != "Después, renombrado" {
		t.Fatalf("a linked pair keeps syncing when its issue leaves the filter, got %q", r.Title)
	}
}

func TestImportFilterDoesNotBlockTheConnectorsOwnIssuesOrSubIssues(t *testing.T) {
	h := newTaskHarness(t, filterConfig)
	// An issue the connector created whose link was lost is linked again, filter or not.
	r := h.jk.newReq(7, "Marcado", "x", "", "public")
	own := h.gh.newIssue("acme/api", "Marcado", text.IssueBody("x", r.ID), "connector")
	h.syncIssue(own)
	if l := h.link(r.ID); l.IssueNodeID != own.NodeID {
		t.Fatal("the connector's own issue must be linked to its requirement")
	}

	// A sub-issue of a synced issue follows its parent: it becomes a task without meeting it.
	_, parent := h.syncedReq(7, "Login")
	sub := h.gh.newIssue("acme/api", "Sub", "x", "dev")
	h.gh.setParent(sub.NodeID, parent, "dev")
	h.syncIssue(sub)
	if _, err := h.st.TaskLinkByIssue(h.ctx, sub.NodeID); err != nil {
		t.Fatalf("the sub-issue must become a task: %v", err)
	}
}

func TestIssueLabelsOnCreatedIssuesAndSubIssues(t *testing.T) {
	h := newTaskHarness(t, filterConfig)
	r, is := h.syncedReq(7, "Etiquetado")
	if !slices.Equal(is.Labels, []string{"from-jiku", "cliente"}) {
		t.Fatalf("the issue must carry issueLabels, got %v", is.Labels)
	}
	tk := h.jk.newTask(7, r.ID, "Tarea", "x", "public")
	h.syncTask(tk.ID)
	if sub := h.subIssueOf(tk.ID); !slices.Equal(sub.Labels, []string{"from-jiku", "cliente"}) {
		t.Fatalf("the sub-issue must carry issueLabels, got %v", sub.Labels)
	}
	h.quiet(r.ID)
	h.quietTask(tk.ID)

	// Removing a label on GitHub is not undone.
	h.gh.edit(is.NodeID, func(i *github.Issue) { i.Labels = []string{"cliente"} })
	h.quiet(r.ID)

	// Project 8 names no labels.
	_, plain := h.syncedReq(8, "Sin etiquetas")
	if len(plain.Labels) != 0 {
		t.Fatalf("no issueLabels, no labels: %v", plain.Labels)
	}
}

func TestIssueRefusedWithLabelsIsCreatedWithout(t *testing.T) {
	h := newTaskHarness(t, filterConfig)
	h.gh.refuseLabels = true
	r, is := h.syncedReq(7, "Repo sin permiso")
	if len(is.Labels) != 0 {
		t.Fatalf("created without labels, got %v", is.Labels)
	}
	tk := h.jk.newTask(7, r.ID, "Tarea", "x", "public")
	h.syncTask(tk.ID)
	h.subIssueOf(tk.ID)
	h.quiet(r.ID)
}
