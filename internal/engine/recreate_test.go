package engine

import (
	"strconv"
	"strings"
	"testing"

	"github.com/gravadigital/jiku-github-sync/internal/jiku"
	"github.com/gravadigital/jiku-github-sync/internal/mapping"
)

// The project moved to another repo by forgetting its pairs: the connector exports its
// requirements and tasks again, to the new defaultRepo.
func TestRequirementRecreatedInAnotherRepoKeepsItsHistory(t *testing.T) {
	h := newTaskHarness(t, taskConfig)
	r, old := h.syncedReq(7, "Login")
	tk := h.jk.newTask(7, r.ID, "Formulario", "x", "public")
	h.syncTask(tk.ID)
	oldSub := h.subIssueOf(tk.ID)
	h.jk.personComment(r.ID, "desde Jiku", "public")
	h.gh.comment(old.NodeID, "client", "desde GitHub")
	h.gh.comment(oldSub.NodeID, "dev", "en el sub-issue")
	h.syncReq(r.ID)
	h.syncTask(tk.ID)
	before := map[int64]string{}
	for _, ref := range []jiku.Ref{jiku.ReqRef(r.ID), jiku.TaskRef(tk.ID)} {
		cs, _ := h.jk.ListComments(h.ctx, ref)
		for _, c := range cs {
			before[c.ID] = c.Body
		}
	}

	for _, l := range []func() error{
		func() error { return h.st.Forget(h.ctx, h.taskLink(tk.ID)) },
		func() error { return h.st.Forget(h.ctx, h.link(r.ID)) },
	} {
		if err := l(); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := mapping.Parse([]byte(strings.Replace(taskConfig, "    repos: [acme/api, acme/web]\n    defaultRepo: acme/api", "    repos: [acme/web]\n    defaultRepo: acme/web", 1)))
	if err != nil {
		t.Fatal(err)
	}
	h.e.SetConfig(cfg)
	h.jk.takeWrites()
	if err := h.e.HandleRequirement(h.ctx, r.ID, true); err != nil { // as the reconciliation does
		t.Fatal(err)
	}

	is := h.issueOf(r.ID)
	if is.Repo != "acme/web" || is.NodeID == old.NodeID {
		t.Fatalf("the requirement must get a new issue in the new repo, got %s#%d", is.Repo, is.Number)
	}
	sub := h.subIssueOf(tk.ID)
	if sub.Repo != "acme/web" || sub.ParentKey() != is.Repo+"#"+strconv.Itoa(is.Number) {
		t.Fatalf("the task must get a new sub-issue under the new issue, got %+v", sub)
	}
	gcs, _ := h.gh.ListComments(h.ctx, is.Repo, is.Number)
	if len(gcs) != 1 || !strings.Contains(gcs[0].Body, "desde Jiku") {
		t.Fatalf("the public Jiku comment is copied to the new issue (the GitHub ones stay in Jiku): %d comments", len(gcs))
	}
	for _, w := range h.jk.takeWrites() {
		if strings.Contains(w, "comment") {
			t.Fatalf("no Jiku comment may change (the old mirrors are history, not deleted comments): %v", w)
		}
	}
	for _, ref := range []jiku.Ref{jiku.ReqRef(r.ID), jiku.TaskRef(tk.ID)} {
		cs, _ := h.jk.ListComments(h.ctx, ref)
		for _, c := range cs {
			if before[c.ID] != c.Body {
				t.Fatalf("Jiku comment %d changed: %q", c.ID, c.Body)
			}
		}
	}
	h.quiet(r.ID)
	h.quietTask(tk.ID)
}

// Recovering lost comment links still notices a comment deleted from the issue itself.
func TestLostLinkOfADeletedCommentIsStillMarked(t *testing.T) {
	h := newHarness(t)
	r := h.jk.newReq(7, "Borrado", "x", "", "public")
	h.syncReq(r.ID)
	is := h.issueOf(r.ID)
	c := h.gh.comment(is.NodeID, "client", "se va")
	h.syncReq(r.ID)
	l := h.link(r.ID)
	l.Comments = nil
	if err := h.st.SaveLink(h.ctx, l); err != nil {
		t.Fatal(err)
	}
	h.gh.deleteComment(is.NodeID, c.ID)
	h.syncReq(r.ID)
	cs, _ := h.jk.ListComments(h.ctx, jiku.ReqRef(r.ID))
	if len(cs) != 1 || !strings.Contains(cs[0].Body, "comentario eliminado en GitHub") {
		t.Fatalf("the mirror of a comment deleted from this issue must say so: %+v", cs)
	}
}
