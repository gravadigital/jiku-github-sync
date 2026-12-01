package engine

import (
	"strings"
	"testing"

	"github.com/gravadigital/jiku-github-sync/internal/jiku"
)

// jikuComments returns the bodies of the Jiku comments of some entities, by comment id.
func (h *harness) jikuComments(refs ...jiku.Ref) map[int64]string {
	out := map[int64]string{}
	for _, ref := range refs {
		cs, _ := h.jk.ListComments(h.ctx, ref)
		for _, c := range cs {
			out[c.ID] = c.Body
		}
	}
	return out
}

func sameComments(t *testing.T, before, after map[int64]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("Jiku comments: %d before, %d after", len(before), len(after))
	}
	for id, b := range before {
		if after[id] != b {
			t.Fatalf("Jiku comment %d changed:\nbefore %q\nafter  %q", id, b, after[id])
		}
	}
}

// A requirement's issue and its task's sub-issue are transferred to a repo the mapping does not
// name yet; the task happens to be synced before its requirement.
func TestTransferredIssueAndSubIssueAreFollowed(t *testing.T) {
	h := newTaskHarness(t, taskConfig)
	r, is := h.syncedReq(7, "Login")
	tk := h.jk.newTask(7, r.ID, "Formulario", "x", "public")
	h.syncTask(tk.ID)
	sub := h.subIssueOf(tk.ID)
	h.jk.personComment(r.ID, "desde Jiku", "public")
	h.gh.comment(is.NodeID, "client", "desde GitHub")
	h.gh.comment(sub.NodeID, "dev", "en el sub-issue")
	h.syncReq(r.ID)
	h.syncTask(tk.ID)
	before := h.jikuComments(jiku.ReqRef(r.ID), jiku.TaskRef(tk.ID))

	newIs := h.gh.transfer(is.NodeID, "acme/other")
	newSub := h.gh.transfer(sub.NodeID, "acme/other")
	h.jk.takeWrites()
	h.gh.takeWrites()
	h.syncTask(tk.ID) // before its requirement: the parent is found through the transfer
	h.syncReq(r.ID)

	l, tl := h.link(r.ID), h.taskLink(tk.ID)
	if l.IssueNodeID != newIs.NodeID || l.Repo != "acme/other" || l.Number != newIs.Number {
		t.Fatalf("the requirement's pair must follow the new issue: %+v", l)
	}
	if tl.Unlinked || tl.ReqID != r.ID || tl.IssueNodeID != newSub.NodeID || tl.ParentNode != newIs.NodeID {
		t.Fatalf("the task's pair must follow its sub-issue, under the same requirement: %+v", tl)
	}
	if got := h.task(tk.ID); got.Req() != r.ID {
		t.Fatalf("the task must stay in its requirement, got %d", got.Req())
	}
	if found, err := h.st.LinkByIssue(h.ctx, newIs.NodeID); err != nil || found.ReqID != r.ID {
		t.Fatalf("the new node must lead to the pair: %v %v", found, err)
	}
	if _, err := h.st.LinkByIssue(h.ctx, is.NodeID); err == nil {
		t.Fatal("the old node's index must be gone")
	}
	if w := h.jk.takeWrites(); len(w) > 0 {
		t.Fatalf("nothing may be written to Jiku (no duplicated or 'deleted' comments, no moved task): %v", w)
	}
	if w := h.gh.takeWrites(); len(w) > 0 {
		t.Fatalf("nothing may be written to GitHub (no copied comments, no notices): %v", w)
	}
	sameComments(t, before, h.jikuComments(jiku.ReqRef(r.ID), jiku.TaskRef(tk.ID)))
	h.quiet(r.ID)
	h.quietTask(tk.ID)

	// It keeps syncing both ways on the new issue.
	h.gh.comment(newIs.NodeID, "client", "después de transferir")
	h.syncReq(r.ID)
	if cs, _ := h.jk.ListComments(h.ctx, jiku.ReqRef(r.ID)); !strings.Contains(cs[len(cs)-1].Body, "después de transferir") {
		t.Fatalf("a new GitHub comment must reach Jiku, got %q", cs[len(cs)-1].Body)
	}
	jc := h.jk.comms[jiku.ReqRef(r.ID)][0] // "desde Jiku"
	h.jk.personEditComment(r.ID, jc.ID, "desde Jiku, editado")
	h.syncReq(r.ID)
	gcs, _ := h.gh.ListComments(h.ctx, newIs.Repo, newIs.Number)
	edited := 0
	for _, c := range gcs {
		if strings.Contains(c.Body, "desde Jiku, editado") {
			edited++
		}
	}
	if edited != 1 || len(gcs) != 3 {
		t.Fatalf("a Jiku edit must reach its copy on the new issue (and only it): %d edited of %d", edited, len(gcs))
	}
	h.quiet(r.ID)
}

// The transferred issue lands in a mapped repo and a poll sees it before the pair is synced:
// it is followed, never imported as a new requirement.
func TestTransferredIssueSeenByAPollIsNotImported(t *testing.T) {
	h := newTaskHarness(t, taskConfig)
	r, is := h.syncedReq(7, "Login")
	tk := h.jk.newTask(7, r.ID, "Formulario", "x", "public")
	h.syncTask(tk.ID)
	sub := h.subIssueOf(tk.ID)

	newIs := h.gh.transfer(is.NodeID, "acme/web")
	newSub := h.gh.transfer(sub.NodeID, "acme/web")
	h.jk.takeWrites()
	h.syncIssue(newSub)
	h.syncIssue(newIs)
	for _, w := range h.jk.takeWrites() {
		if strings.Contains(w, "create") || strings.Contains(w, "comment") {
			t.Fatalf("a transferred issue must not be imported: %v", w)
		}
	}
	if l := h.link(r.ID); l.IssueNodeID != newIs.NodeID {
		t.Fatalf("the pair must follow the new issue: %+v", l)
	}
	if tl := h.taskLink(tk.ID); tl.IssueNodeID != newSub.NodeID || tl.Unlinked {
		t.Fatalf("the task's pair must follow the new sub-issue: %+v", tl)
	}
	h.quiet(r.ID)
	h.quietTask(tk.ID)
}

// A comment deleted after the transfer (it has no copy) is still marked as deleted in Jiku.
func TestCommentDeletedAfterTransferIsStillMarked(t *testing.T) {
	h := newHarness(t)
	r := h.jk.newReq(7, "Borrar", "x", "", "public")
	h.syncReq(r.ID)
	is := h.issueOf(r.ID)
	h.gh.comment(is.NodeID, "client", "se va")
	h.syncReq(r.ID)
	newIs := h.gh.transfer(is.NodeID, "acme/web")
	gcs, _ := h.gh.ListComments(h.ctx, newIs.Repo, newIs.Number)
	h.gh.deleteComment(newIs.NodeID, gcs[0].ID)
	h.syncReq(r.ID)
	cs, _ := h.jk.ListComments(h.ctx, jiku.ReqRef(r.ID))
	if len(cs) != 1 || !strings.Contains(cs[0].Body, "comentario eliminado en GitHub") {
		t.Fatalf("the mirror of a deleted comment must say so: %+v", cs)
	}
	h.quiet(r.ID)
}
