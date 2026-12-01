# Changelog

Format: [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versioning: [SemVer](https://semver.org/).

## Versioning policy

The connector has a single version number, the one of the `vX.Y.Z` tag. It is not written in any code
file: the binary receives it at build time (`ARG VERSION` in the `Dockerfile`) and
`jiku-github-sync version` prints it.

| Bump      | When |
| --------- | ---- |
| **major** | A breaking change in the configuration (mapping format, environment variables) or in the state kept in the KV that needs a migration. |
| **minor** | New functionality, backwards compatible. |
| **patch** | Fixes and internal changes with no effect on configuration or state. |

### Cutting a release

`[Unreleased]` is moved to a `## [X.Y.Z] - YYYY-MM-DD` section, committed, brought to `main` and tagged:

```sh
git tag vX.Y.Z && git push origin vX.Y.Z
```

Pushing the tag is what publishes. `release.yml` checks that the CHANGELOG has the tag's section, runs vet,
lint and the tests, and only then publishes `gravadigital/jiku-github-sync` to Docker Hub with the tags
`X.Y.Z`, `X.Y` and `latest`. A tag without its section fails before anything is built. The step by step
for agents is in [CLAUDE.md](CLAUDE.md#cutting-a-release).

## [Unreleased]

## [1.3.4] - 2026-12-01

A sub-issue seen before its new parent becomes the parent's task, whatever the order. An installation
upgraded from 1.3.3 keeps working exactly as before, with the same mapping and state.

### Fixed

- **A sub-issue seen before its new parent becomes the parent's task.** When a parent issue and its
  sub-issues were all new, a poll took them by last update: a parent edited after its sub-issues
  came last, and the sub-issues had already been imported as requirements of their own (which
  cannot be turned into tasks later). Now a sub-issue whose parent has no pair but would be
  imported (open, newer than the connector, meeting the `importFilter`) imports the parent first
  and becomes its task. A sub-issue whose parent does not meet the `importFilter` is still a
  requirement of its own.

## [1.3.3] - 2026-12-01

Issues transferred to another repo keep syncing, with their tasks and comments. An installation
upgraded from 1.3.2 keeps working exactly as before, with the same mapping and state.

### Fixed

- **Issues transferred to another repo keep syncing, with their tasks and comments.** GitHub's
  transfer now creates a new issue: new node id, new number and new comment ids (the Project card
  stays). The connector followed the old repo#number to the new issue, but kept the old node id: a
  task synced before its requirement found its sub-issue under an unknown parent and was unlinked,
  and the comments written on GitHub were marked as deleted in Jiku and copied again. Now the pair
  is stored under the new issue, the tasks keep their requirement, and each comment link moves to
  its copy (matched by the connector's marker, or by author and text). A transferred issue seen by a
  poll in a mapped repo is followed, never imported as a new requirement.

## [1.3.2] - 2026-11-30

A requirement or task whose issue is created again keeps its comment history in Jiku. An installation
upgraded from 1.3.1 keeps working exactly as before, with the same mapping and state.

### Fixed

- **A requirement or task whose issue is recreated elsewhere keeps its comments in Jiku.** When a
  pair was created again (for example in another repo), the Jiku comments that had come from the old
  issue were taken for comments of the new one, found missing there, and overwritten with
  "_(comentario eliminado en GitHub)_". A mirror is now only linked again to a comment of the issue
  its attribution points to.

## [1.3.1] - 2026-11-30

Moving a mapped project to another GitHub Project is safe: the new Project's cards take Jiku's state
and priority. An installation upgraded from 1.3.0 keeps working exactly as before, with the same
mapping and state.

### Fixed

- **Moving a project to another GitHub Project no longer wipes priorities in Jiku.** The new
  Project's cards came with an empty Priority, which was read as someone clearing it on GitHub, and
  every requirement and task went to `sin_prioridad`. A pair whose card is a different item than
  in its last sync (another Project, or a card removed and added again) now takes its Project
  fields from Jiku. Changing `githubProject` moves every linked issue to the new Project with Jiku's
  state and priority.

## [1.3.0] - 2026-11-30

A project can choose which GitHub issues come to Jiku, and label what the connector creates on
GitHub. An installation upgraded from 1.2.0 keeps working exactly as before, with the same mapping
and state.

### Added

- **`importFilter` per project: which GitHub issues come to Jiku.** With it, a new issue of the
  repos becomes a requirement only when it meets at least one condition: assigned to one of
  `assignees` or carrying one of `labels` (case is ignored). One that meets it later (labelled or
  assigned after it was opened) comes in then. It decides only what comes in: linked pairs keep
  syncing, the sub-issues of a synced issue still become tasks, and the connector's own issues are
  always linked. The initial sync's plan leaves the same issues out (and counts them), and `verify`
  does not report them as unpaired.
- **`issueLabels` per project: labels on every issue and sub-issue the connector creates.** Set at
  creation only. If GitHub refuses the creation with them, the issue is created without them and a
  warning is logged. A label that is also a type label of the project's preset is rejected.
- `check-config` warns about labels of `importFilter` and `issueLabels` missing from the repos.

### Changed

- Creating a sub-issue whose issue type GitHub refuses now logs "creating the issue with its type
  failed" (it said "the sub-issue"): requirements and tasks share the same creation path.

### Notes for existing installations

- Both keys are optional: a mapping without them works exactly as before, and the state kept in
  Jiku's KV does not change.
- `issueLabels` needs the connector's account to have push access to the repos (a GitHub App:
  Issues read/write, as before); without it GitHub drops the labels silently.

## [1.2.0] - 2026-11-25

The GitHub Project of a mapped project can be named as its page shows it. An installation upgraded
from 1.1.0 keeps working exactly as before, with the same mapping and state.

### Added

- **`githubProject` accepts what the Project's page shows.** Besides the node id (`PVT_…`, which
  only the API or `gh` gave), it now takes `owner/number` (`acme-org/12`) or the Project's URL
  (`https://github.com/orgs/acme-org/projects/12`, `users/<login>/…` too). The connector looks the
  node id up with the project's own credentials on start and on every reload; an unchanged reference
  is not looked up again on a reload. If it cannot be found (wrong number, or the credentials do not
  see it), the service does not start, and a reload keeps the previous mapping and logs why. With a
  GitHub App credential the Project's owner must be the organization of the project's repos.
  Existing mappings with a node id keep working unchanged.

### Notes for existing installations

- Nothing to do: a `githubProject` written as a node id is used as before, without asking GitHub.
- To switch to `owner/number` or the URL, the project's credentials must be able to read the Project
  (they already need it to sync its fields). The change is picked up by a reload, without a restart.
- With a GitHub App credential, an `owner/number` or URL whose owner is not the organization of the
  project's repos is now rejected when the mapping is loaded (an installation token could never reach
  it anyway).

## [1.1.0] - 2026-11-17

Tasks of the requirements, synced with sub-issues of their issues. Off until a project turns it on:
an installation upgraded from 1.0.0 keeps working exactly as before, on the same state.

### Added

- **Tasks ↔ sub-issues (opt-in per project, `tasks.enabled`).** A public task of a synced requirement
  becomes a sub-issue of the requirement's issue, in the same repository; a new sub-issue of a synced
  issue becomes a public task of its requirement (state `backlog`, no responsible people). Title,
  description, state, priority (when the sub-issue is on the Project), comments and attachments are
  synced as for requirements, the latest change winning field by field. `finalizado` / `cancelado`
  close the sub-issue as completed / not planned; reopening goes back to the last open state.
- **Hierarchy both ways.** Moving a task to another synced requirement moves its sub-issue under that
  requirement's issue, and moving a sub-issue under another synced issue moves the task; when both
  moved, the latest change wins (GitHub's timeline says when the parent changed).
- **What stays out, and how pairs stop syncing.** Tasks without a requirement, internal tasks and
  tasks of a requirement that is not synced never leave Jiku; sub-issues of sub-issues are ignored
  (Jiku has no subtasks). A task that becomes internal, or leaves the synced requirements, stops
  syncing with a note on the sub-issue (moved to an unsynced requirement, the sub-issue is also
  taken out of its parent). A sub-issue detached on GitHub, or moved under an issue that is not
  synced, stops syncing with an internal note on the task, which stays where it is in Jiku; each
  pair is revived only by the side that unlinked it. A requirement that stops syncing takes its
  tasks with it, and brings them back when it is revived; a requirement that starts syncing brings
  its public tasks.
- **An issue already synced as a requirement that becomes a sub-issue stays a requirement** (Jiku
  cannot turn one into a task): an internal note is left on it once.
- **Tasks' initial sync** (`tasks.initialSync`: `plan` by default, `apply`, `off`): once tasks are
  turned on, the open public tasks of synced requirements and the open sub-issues of their issues
  are linked (same title, unique under that requirement, or the connector's marker) or created on
  the other side. It runs inside `serve`, after the requirements' initial sync, and is logged one
  line per item like the requirements' plan.
- **`taskStatus` in a field preset**: the Status mapping for tasks' states (`backlog`, `activo`,
  `en_revision`, `finalizado`, `cancelado`). Without it the sub-issues are not added to the Project
  and only open/closed is synced. `tasks.issueType` sets the issue type of the sub-issues created
  from tasks. `check-config` and the mapping check validate `taskStatus` against the Project.
- **Parents sweep.** Linking or unlinking a sub-issue does not change either issue's `updated_at`, so
  the poller reads the parents of each repo's open issues (one GraphQL query per 100 issues, only for
  projects with tasks) and syncs the ones whose parent changed. The webhook receiver takes the
  `sub_issues` event.
- **Verification** compares task pairs too (fields, state, column, parent, comments) and lists open
  public tasks of synced requirements without a sub-issue and open sub-issues of synced issues
  without a task.

### Changed

- The Jiku event consumer subscribes to every event type and keeps requirement and task events
  (task events only for projects with tasks turned on), so turning tasks on by reloading the mapping
  needs no restart.

### Notes for existing installations

- **Nothing changes until a project turns tasks on.** Without a `tasks` section the connector syncs
  exactly as before (a new sub-issue is still imported as a requirement), and the state written by
  1.0.0 is read as it is: no migration.
- **To turn tasks on**, add a `taskStatus` to the project's field preset (optional) and
  `tasks: { enabled: true }` to the project. The tasks' initial sync starts in `plan`: read the plan in
  the logs (`tasks initial sync plan`), then set `tasks.initialSync: apply`. New tasks and sub-issues
  are synced from the moment tasks are turned on, whatever the mode.
- **Sub-issues created while running 1.0.0 were imported as requirements**, and stay requirements
  (each gets an internal note when tasks are turned on; the plan lists them as skipped).
- **GitHub permissions:** none new. Sub-issues are written with the same Issues read/write
  permission (`repo` scope for a token).
- **Jiku permissions:** none new. The `internal-app` role already allows `tasks.new`,
  `tasks.{id}.edit`, `tasks.{id}.comment` and the tasks and attachments queries. Comments copied to a
  task notify nobody (Jiku has no task subscriptions).
- **State in the KV**: new keys `link.t.*`, `link.ti.*`, `pending.t.*`, `pending.ti.*` and new
  optional fields in `project.*` and in links. Existing keys keep their shape.

## [1.0.0] - 2026-11-12

First release: a service that keeps the requirements of Jiku projects and the issues of GitHub
repositories (and their Project v2) in sync, from outside Jiku.

### Added

- **Sync both ways between Jiku requirements and GitHub issues.** Every public requirement of a
  mapped project gets its issue; every new issue of a mapped repository becomes a public requirement
  and is added to the project's GitHub Project. Title, description, state (open/closed and the
  Project's Status column), priority and type are synced, and the latest change wins, field by
  field. Internal requirements never leave Jiku; a requirement that becomes internal stops syncing
  (a note is left on the issue) and is revived if it becomes public again.
- **States.** `resuelto` / `cancelado` close the issue as completed / not planned; the open states
  map to Status columns. Closing the issue of an `incidencia` resolves it with
  `resolutionType: otro`; reopening goes back to the last open state. A column can map to a state
  plus an internal comment (e.g. a blocked column → `en_cola`); an unmapped column changes nothing
  and leaves an internal comment. Cards left without a column are put back from Jiku.
- **Comments.** Public Jiku comments go to GitHub from the connector's account with an attribution
  line; GitHub comments become public Jiku comments with a link to the original. Edits follow their
  source; a comment deleted on GitHub is marked as deleted in Jiku.
- **Attachments of descriptions and comments.** Jiku images become embedded GitHub attachments;
  other Jiku files are named on GitHub. GitHub attachments become Jiku files of the requirement or
  comment, or a note with a link when Jiku refuses them. Each pair remembers the files present on
  both sides, so texts edited back and forth do not copy them again.
- **Mapping file** (`SYNC_CONFIG`): projects, repositories, the GitHub Project, and reusable field
  presets resolved by name at runtime (states, priorities, types), so a Project's options can change
  without a code change. Hot reload; a reload that does not validate is rejected and the previous
  mapping keeps working.
- **GitHub credentials per client**: a named token (from an environment variable or a file) or the
  connector's GitHub App with one installation per organization. Each credential is its own client
  with its own rate limits; the identity of each one is logged on startup.
- **Initial sync** of what already exists (`initialSync: plan | apply | off`), run by the service
  itself: open requirements and issues with their comments; existing items are linked only when
  their titles are exactly the same, anything else is created on the other side. `plan` logs the
  plan without writing.
- **Service operation**: GitHub polling (issues, comments, Project item values), Jiku's
  requirement events, a periodic reconciliation that catches whatever a missed event or poll left
  behind (including requirements that became public or were reopened while the connector was down),
  a periodic read-only verification of every pair, an HMAC-verified webhook receiver, `/healthz` and
  `/readyz`. Fresh changes are synced before background work.
- **Recovery**: creations interrupted between the write and storing the pair are found again by
  their markers, never duplicated; the connector's own writes never echo back.
- **State** in the connector's own space of Jiku's KV: no change in Jiku, no tags.
- Startup and `check-config` report a mapped repository that is public.
- Diagnostic commands: `check-config`, `sync-inicial [--dry-run]`, `verify`, `healthcheck`,
  `version`.
- Distroless Docker image (`gravadigital/jiku-github-sync`), CI (`ci.yml`, `dev-images.yml`,
  `release.yml`) and `docker-compose.local.yml` to run next to Jiku's local stack.
