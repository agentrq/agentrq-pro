# AgentRQ Pro: notes for agents

Loaded for every task here, so it holds only what the code does not show. Each
add-on's `NOTES.md` has the decisions behind its own code: **read it before you
change that add-on**.

## Layers

`golangci-lint run` checks them (`.golangci.yml`, v2.16.0 as in CI).

- **handler**: a mapper turns the request into a view, then an entity, and the
  answer back. It calls the controller with entities.
- **controller**: entities only. A mapper makes models of them for a
  repository, or a service's own types.
- **repository**: models only. **service**: types of its own only.
- **An add-on's top Go files only wire these together**: no logic, no SQL.

`authn/internal` is the split to copy. The lint has traps:

- A new package is checked only once its path is in a rule of `.golangci.yml`;
  `go test ./internal/layers` fails until it is.
- It sees direct imports only, not what a package brings in through another.
- A repository may take the types of `backend/addon`: the server calls its
  hooks and accounts in its own transaction.
- Some controllers of Teams and Projects are older and take a `*gorm.DB`.
  Don't copy them.
- **A transaction:** the repository has `Transaction(ctx, func(Repository) error)`,
  and `In(tx)`, with its context, for a hook the server calls in its own. A controller never sees a
  `*gorm.DB`.

## AgentRQ is a pinned submodule

- **Never edit `agentrq/` here.** Change agentrq/agentrq, wait for its release,
  then move the pin in a pull request. CI refuses a pin that is not a release.
- **Run `sh scripts/link.sh` after a fresh checkout and after adding an
  add-on**: it builds the add-ons into the submodule, in files git ignores.
- `go mod tidy -e`, not `go mod tidy`: AgentRQ's own tests import mocks that
  the submodule does not hold.

## An add-on is a top folder

- Go files at its top register it with `backend/addon`, as
  [AgentRQ's docs/ADDONS.md](https://github.com/agentrq/agentrq/blob/main/docs/ADDONS.md)
  describes. The rest is in `internal/` (Teams' is not: Projects builds on it).
- `frontend/index.js`, if any, is its web part, and `qa/*.spec.js`, if any, its
  end-to-end checks.
- **Every signed-in route needs a scope name**:
  `r.Get("/notes", list).Name("note:list")`. The server does not start with a
  route that has none.

## Goroutines

The server recovers no goroutine of an add-on's, so a panic in one ends it.
New background work defers `internal/recovered.Log`, around each item so the
next still runs; most older goroutines have none yet.

## Tests

```sh
go test ./...                       # the add-ons' Go tests
npm run test:coverage               # their web tests
```

- **A timed job begins each round with `addon.Round`**, before it reads, and
  ends it before it waits. Without it a job works on through maintenance mode:
  a webhook delivery is sent, cannot be marked as sent, and is sent again.
- **Coverage is 100%, and a Go package counts only what its own tests run.**
  Code moved to another package needs its tests there.
- **Database code runs on SQLite and on Postgres.** Without
  `AGENTRQ_TEST_POSTGRES_DSN` the Postgres cases do not run, and nothing fails:
  set it (`test.yml` has one) before you call a query done.

## A merge to `main` is a release

One that changes the image ships it at once, as `latest`; what does not is
listed in `release.yml`. See [Releases](README.md#releases).

Label a pull request `deploy:by-hand` when an update to it needs a stop first
or a step by hand: servers that update by themselves then wait for a person.
