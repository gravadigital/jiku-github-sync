package mapping

import (
	"strings"
	"testing"
)

func loadExample(t *testing.T) *File {
	t.Helper()
	f, err := Load("../../config.example.yaml")
	if err != nil {
		t.Fatalf("example config: %v", err)
	}
	return f
}

func TestExampleConfigIsValid(t *testing.T) {
	f := loadExample(t)
	p := f.Project(123)
	if p == nil || p.Fields == nil {
		t.Fatal("project 123 with its preset expected")
	}
	if f.ProjectForRepo("ACME-ORG/example-web") != p {
		t.Fatal("repo lookup must be case-insensitive")
	}
}

func TestStatus(t *testing.T) {
	p := loadExample(t).Project(123)
	if tg, ok := p.StateFromOption("Ideas"); !ok || tg.State != "analisis" {
		t.Fatalf("Ideas -> %v %v", tg, ok)
	}
	if tg, ok := p.StateFromOption("Blocked"); !ok || tg.State != "en_cola" || !strings.Contains(tg.Comment, "{login}") {
		t.Fatalf("Blocked long form -> %+v", tg)
	}
	if _, ok := p.StateFromOption("QA"); ok {
		t.Fatal("an unmapped option must report !ok")
	}
	if opt, set := p.OptionForState("revision"); !set || opt != "Review" {
		t.Fatalf("revision -> %q %v", opt, set)
	}
	if _, set := p.OptionForState("cancelado"); set {
		t.Fatal("null in toGithub means leave the field as it is")
	}
}

func TestPriority(t *testing.T) {
	p := loadExample(t).Project(123)
	cases := map[string]string{"Critical": "urgente", "": "sin_prioridad", "Lowest": "sin_prioridad", "Low": "baja"}
	for opt, want := range cases {
		if got, ok := p.PriorityFromOption(opt); !ok || got != want {
			t.Errorf("%q -> %q %v, want %q", opt, got, ok, want)
		}
	}
	if opt, ok := p.OptionForPriority("sin_prioridad"); !ok || opt != "" {
		t.Errorf("sin_prioridad -> %q %v, want clear", opt, ok)
	}
}

func TestType(t *testing.T) {
	p := loadExample(t).Project(123)
	if got, ok := p.TypeFromGithub("Bug", []string{"enhancement"}); !ok || got != "incidencia" {
		t.Errorf("issue type wins: %q", got)
	}
	if got, ok := p.TypeFromGithub("", []string{"enhancement"}); !ok || got != "mejora" {
		t.Errorf("label fallback: %q", got)
	}
	if _, ok := p.TypeFromGithub("", nil); ok {
		t.Error("nothing matches -> !ok")
	}
	if name, set := p.IssueTypeForJiku("otro"); !set || name != "" {
		t.Errorf("otro -> remove type, got %q %v", name, set)
	}
}

func TestValidationErrors(t *testing.T) {
	bad := `
fieldMappings:
  x:
    status:
      field: Status
      toJiku: {"A": nope}
      toGithub: {wrong: "A"}
projects:
  - jikuProject: 1
    repos: [a/b]
    defaultRepo: c/d
    fieldMapping: missing
  - jikuProject: 2
    repos: [a/b, bad]
    defaultRepo: a/b
`
	_, err := Parse([]byte(bad))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{`"nope" is not a Jiku state`, `"wrong" is not a Jiku state`, "must be one of repos",
		`preset "missing" does not exist`, "already mapped to project 1", `"bad" is not owner/name`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing error %q in:\n%v", want, err)
		}
	}
}

func TestUnknownKeysRejected(t *testing.T) {
	_, err := Parse([]byte("projects:\n  - jikuProject: 1\n    repo: a/b\n"))
	if err == nil || !strings.Contains(err.Error(), "repo") {
		t.Fatalf("a typo in a key must fail, got %v", err)
	}
}

func TestInitialSyncMode(t *testing.T) {
	f, err := Parse([]byte("projects:\n  - jikuProject: 1\n    repos: [a/b]\n    defaultRepo: a/b\n    initialSync: apply\n"))
	if err != nil || f.Project(1).InitialSyncMode() != InitialSyncApply {
		t.Fatalf("valid apply mode: %v", err)
	}
	if def, _ := Parse([]byte("projects:\n  - jikuProject: 1\n    repos: [a/b]\n    defaultRepo: a/b\n")); def.Project(1).InitialSyncMode() != InitialSyncPlan {
		t.Fatal("the default mode is plan: nothing is written until someone says apply")
	}
	if _, err = Parse([]byte("projects:\n  - jikuProject: 1\n    repos: [a/b]\n    defaultRepo: a/b\n    initialSync: yes\n")); err == nil || !strings.Contains(err.Error(), "initialSync") {
		t.Fatalf("an invalid mode must fail: %v", err)
	}
	if _, err = Parse([]byte("projects:\n  - jikuProject: 1\n    repos: [a/b]\n    defaultRepo: a/b\n    links: []\n")); err == nil {
		t.Fatal("there are no manual links: the key must be rejected")
	}
}

func TestCredentials(t *testing.T) {
	ok := `
credentials:
  client-a: { token: { env: GITHUB_TOKEN_A } }
  client-b: { app: { installations: { org-b: 42 } } }
projects:
  - { jikuProject: 1, repos: [org-a/x, other-a/y], defaultRepo: org-a/x, credentials: client-a }
  - { jikuProject: 2, repos: [ORG-B/z], defaultRepo: ORG-B/z, credentials: client-b }
`
	f, err := Parse([]byte(ok))
	if err != nil {
		t.Fatal(err)
	}
	if f.Project(1).CredentialName() != "client-a" {
		t.Fatal("named credential")
	}
	if id, found := f.Credentials["client-b"].App.Installation("org-b"); !found || id != 42 {
		t.Fatal("installation lookup is case-insensitive")
	}
	if def, _ := Parse([]byte("projects:\n  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b }\n")); def.Project(1).CredentialName() != DefaultCredential {
		t.Fatal("without a credentials section the default (GITHUB_TOKEN) is used")
	}
	bad := `
credentials:
  both: { token: { env: A }, app: { installations: { o: 1 } } }
  envfile: { token: { env: A, file: /x } }
  app-b: { app: { installations: { org-b: 7 } } }
projects:
  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b }
  - { jikuProject: 2, repos: [a/c], defaultRepo: a/c, credentials: nope }
  - { jikuProject: 3, repos: [org-b/x, org-c/y], defaultRepo: org-b/x, credentials: app-b }
  - { jikuProject: 4, repos: [org-d/x], defaultRepo: org-d/x, credentials: app-b }
`
	_, err = Parse([]byte(bad))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"exactly one of token or app", "exactly one of env or file", "projects[0].credentials is required",
		`"nope" does not exist`, "all repos must be in one organization", "no installation for org-d"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%v", want, err)
		}
	}
}

func TestTasks(t *testing.T) {
	f := loadExample(t)
	p := f.Project(123)
	if !p.TasksEnabled() || p.TaskInitialSyncMode() != InitialSyncPlan {
		t.Fatalf("the example turns tasks on, in plan mode: %+v", p.Tasks)
	}
	if tg, ok := p.TaskStatus().Target("In Progress"); !ok || tg.State != "activo" {
		t.Fatalf("In Progress -> %+v %v", tg, ok)
	}
	if opt, set := p.TaskStatus().Option("cancelado"); set || opt != "" {
		t.Fatalf("cancelado -> null must leave the card: %q %v", opt, set)
	}
	off, err := Parse([]byte("projects:\n  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if off.Project(1).TasksEnabled() || off.Project(1).TaskStatus() != nil {
		t.Fatal("without a tasks section tasks are off")
	}
	_, err = Parse([]byte(`
fieldMappings:
  m:
    taskStatus: { field: Status, toJiku: { "X": analisis }, toGithub: { resuelto: "Done" } }
projects:
  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b, fieldMapping: m, tasks: { enabled: true, initialSync: maybe } }
`))
	for _, want := range []string{`taskStatus.toJiku["X"]: "analisis"`, `taskStatus.toGithub: "resuelto"`, `tasks.initialSync: "maybe"`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q in %v", want, err)
		}
	}
}

func TestImportFilter(t *testing.T) {
	f, err := Parse([]byte(`
projects:
  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b }
  - jikuProject: 2
    repos: [a/c]
    defaultRepo: a/c
    importFilter: { assignees: [Alice-Dev], labels: [jiku] }
  - jikuProject: 3
    repos: [a/d]
    defaultRepo: a/d
    importFilter: { labels: [jiku, cliente] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if !f.Project(1).ImportAllowed(nil, nil) {
		t.Fatal("without a filter every issue is imported")
	}
	p := f.Project(2)
	for _, c := range []struct {
		assignees, labels []string
		want              bool
	}{
		{nil, nil, false},
		{[]string{"alice-dev"}, nil, true},
		{[]string{"bob-dev"}, []string{"JIKU"}, true},
		{[]string{"bob-dev"}, []string{"bug"}, false},
	} {
		if got := p.ImportAllowed(c.assignees, c.labels); got != c.want {
			t.Errorf("assignees %v labels %v: got %v, want %v", c.assignees, c.labels, got, c.want)
		}
	}
	if f.Project(3).ImportAllowed([]string{"alice-dev"}, nil) || !f.Project(3).ImportAllowed(nil, []string{"cliente"}) {
		t.Fatal("a labels-only filter ignores assignees")
	}

	_, err = Parse([]byte(`
projects:
  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b, importFilter: {} }
  - { jikuProject: 2, repos: [a/c], defaultRepo: a/c, importFilter: { labels: [" "] } }
`))
	for _, want := range []string{"projects[0].importFilter needs at least one assignee or label", "projects[1].importFilter.labels[0] is empty"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q in %v", want, err)
		}
	}
}

func TestIssueLabels(t *testing.T) {
	f, err := Parse([]byte(`
projects:
  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b, issueLabels: [from-jiku, cliente] }
`))
	if err != nil {
		t.Fatal(err)
	}
	if ls := f.Project(1).IssueLabels; len(ls) != 2 || ls[0] != "from-jiku" {
		t.Fatalf("issueLabels %v", ls)
	}
	_, err = Parse([]byte(`
fieldMappings:
  m:
    type: { label: { "type/bug": incidencia } }
projects:
  - { jikuProject: 1, repos: [a/b], defaultRepo: a/b, fieldMapping: m, issueLabels: [Type/Bug, ""] }
`))
	for _, want := range []string{`"Type/Bug" is also a type label of preset "m"`, "projects[0].issueLabels[1] is empty"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q in %v", want, err)
		}
	}
}
