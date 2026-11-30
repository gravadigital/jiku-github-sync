package verify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gravadigital/jiku-github-sync/internal/github"
	"github.com/gravadigital/jiku-github-sync/internal/jiku"
	"github.com/gravadigital/jiku-github-sync/internal/mapping"
	"github.com/gravadigital/jiku-github-sync/internal/state"
)

type fakeLister struct{ issues []*github.Issue }

func (f *fakeLister) ListIssues(_ context.Context, repo string, _ time.Time, _ string) ([]*github.Issue, error) {
	var out []*github.Issue
	for _, is := range f.issues {
		if is.Repo == repo {
			out = append(out, is)
		}
	}
	return out, nil
}

type fakeJiku struct{ jiku.API }

func (fakeJiku) ListRequirements(context.Context, int64, map[string]any) ([]*jiku.Requirement, error) {
	return nil, nil
}

func TestUnpairedIssuesLeftOutByTheFilterAreNotMissing(t *testing.T) {
	cfg, err := mapping.Parse([]byte(`
projects:
  - jikuProject: 7
    repos: [acme/api]
    defaultRepo: acme/api
    importFilter: { labels: [jiku] }
`))
	if err != nil {
		t.Fatal(err)
	}
	gh := &fakeLister{issues: []*github.Issue{
		{NodeID: "I1", Repo: "acme/api", Number: 1, Title: "Fuera del filtro", State: "open"},
		{NodeID: "I2", Repo: "acme/api", Number: 2, Title: "Dentro", State: "open", Labels: []string{"jiku"}},
	}}
	r, err := Run(context.Background(), nil, gh, fakeJiku{}, state.New(state.NewMem()), cfg.Project(7))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Missing) != 1 || !strings.Contains(r.Missing[0], "acme/api#2") {
		t.Fatalf("only the issue that meets the filter lacks its pair: %v", r.Missing)
	}
}
