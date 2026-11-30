package checkconfig

import (
	"context"
	"strings"
	"testing"

	"github.com/gravadigital/jiku-github-sync/internal/github"
	"github.com/gravadigital/jiku-github-sync/internal/mapping"
)

type fakeGH struct{ labels map[string][]string }

func (fakeGH) GetRepo(_ context.Context, repo string) (*github.Repo, error) {
	return &github.Repo{FullName: repo, Visibility: "private", HasIssues: true}, nil
}

func (fakeGH) OrgIssueTypes(context.Context, string) ([]string, error) { return nil, nil }

func (f fakeGH) ListLabels(_ context.Context, repo string) ([]string, error) {
	return f.labels[repo], nil
}

func (fakeGH) ProjectSchema(context.Context, string) (*github.ProjectSchema, error) {
	return nil, github.ErrNotFound
}

func TestLabelsOfTheMapping(t *testing.T) {
	cfg, err := mapping.Parse([]byte(`
projects:
  - jikuProject: 7
    repos: [acme/api, acme/web]
    defaultRepo: acme/api
    importFilter: { labels: [jiku, nadie] }
    issueLabels: [From-Jiku]
`))
	if err != nil {
		t.Fatal(err)
	}
	gh := fakeGH{labels: map[string][]string{"acme/api": {"jiku", "from-jiku"}, "acme/web": {"bug"}}}
	var warns []string
	for _, f := range Run(context.Background(), gh, cfg, 0) {
		if f.Level == Warn {
			warns = append(warns, f.Msg)
		}
	}
	got := strings.Join(warns, "\n")
	for _, want := range []string{`importFilter.labels "nadie" no existe en ningún repo`, `issueLabels "From-Jiku" no existe en acme/web`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing warning %q in:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{`"jiku" no existe`, `"From-Jiku" no existe en acme/api`} {
		if strings.Contains(got, unwanted) {
			t.Errorf("unexpected warning %q in:\n%s", unwanted, got)
		}
	}
}
