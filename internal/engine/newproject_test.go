package engine

import (
	"testing"

	"github.com/gravadigital/jiku-github-sync/internal/jiku"
)

func TestNewProjectGetsJikuStateAndPriority(t *testing.T) {
	h := newHarness(t)
	r := h.jk.newReq(7, "Migrado", "x", "", "public")
	h.jk.editReq(r.ID, func(x *jikuReq) { x.State = "desarrollo"; x.Priority = "alta" })
	h.syncReq(r.ID)
	is := h.issueOf(r.ID)

	// The mapping names another Project: its card comes with the workflow's Inbox and no priority.
	h.gh.moveToNewProject()
	h.clk.tick()
	h.syncReq(r.ID)
	if got, _ := h.jk.GetRequirement(h.ctx, r.ID); got.State != "desarrollo" || got.Priority != "alta" {
		t.Fatalf("Jiku must keep its values, got state=%s priority=%s", got.State, got.Priority)
	}
	it, _ := h.gh.ItemForIssue(h.ctx, is.NodeID, "P")
	if it == nil || it.Values["Status"].Option != "In Progress" || it.Values["Priority"].Option != "High" {
		t.Fatalf("the new card must say Jiku's state and priority, got %+v", it)
	}
	h.quiet(r.ID)

	// Afterwards a person's change in the new Project goes to Jiku as usual.
	h.gh.setField(is.NodeID, "Priority", "Low", "client")
	h.syncReq(r.ID)
	if got, _ := h.jk.GetRequirement(h.ctx, r.ID); got.Priority != "baja" {
		t.Fatalf("a person's change in the new Project must reach Jiku, got %s", got.Priority)
	}
	h.quiet(r.ID)
}

func TestNewProjectGetsTaskStateAndPriority(t *testing.T) {
	h := newTaskHarness(t, taskConfig)
	r, _ := h.syncedReq(7, "Login")
	tk := h.jk.newTask(7, r.ID, "Formulario", "x", "public")
	h.jk.editTask(tk.ID, func(x *jiku.Task) { x.State = "activo"; x.Priority = "urgente" })
	h.syncTask(tk.ID)
	sub := h.subIssueOf(tk.ID)

	h.gh.moveToNewProject()
	h.clk.tick()
	h.syncReq(r.ID)
	h.syncTask(tk.ID)
	if got := h.task(tk.ID); got.State != "activo" || got.Priority != "urgente" {
		t.Fatalf("the task must keep its values, got state=%s priority=%s", got.State, got.Priority)
	}
	it, _ := h.gh.ItemForIssue(h.ctx, sub.NodeID, "P")
	if it == nil || it.Values["Status"].Option != "In Progress" || it.Values["Priority"].Option != "Critical" {
		t.Fatalf("the new card must say the task's state and priority, got %+v", it)
	}
	h.quietTask(tk.ID)
	h.quiet(r.ID)
}
