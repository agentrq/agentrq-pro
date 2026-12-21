<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

# Imports: notes for maintainers

> Read before changing the import endpoint, its jobs or its worker.

A person uploads the `.json.gz` file core's Export my data downloads; it is
checked at once and imported in the background into their account.

- **Imports are an add-on**, using only AgentRQ's public `backend/addon`
  package: its one table is `addon_imports_jobs`, its web part a component
  in core's `accountDataParts` slot. Core owns every rule of what comes in:
  `Host.CheckAccountImport` and `Host.ImportAccount`. Never check the file's
  content here; hand it to core.
- **One route, `POST /api/v1/account/import`**, whose body is the raw gzip.
  Its checks run in this order, and a test pins each: gzip magic, the gzip
  itself, 64 MiB unpacked (read through a `LimitReader` of the cap + 1, so a
  gzip bomb is never inflated past it), one active job per account (409),
  the daily cap (429 with `Retry-After`), then core's check. Without
  `?confirm=true` that is all: 200 with core's plan (counts, `unchanged`,
  `skipped`), status `checked`, no id, nothing kept, no telemetry. The page
  shows the plan for the person to approve, then sends the same file again
  with `confirm=true`: checked again, and only then is a row written (202).
  Keeping nothing before approval is why the file travels twice.
- **What is eligible is core's rule** (the account's cutoff, ids kept, what is
  left out and why): the page, the README and the done email only say it.
  Keep their words in step with core's `ImportAccountData` doc.
- **The job's id names the run** (`Host.ImportAccount`'s key, in decimal):
  core keeps it with the account's cutoff, so an attempt after one that
  committed is answered with that one's counts and writes nothing.
- **Validation is synchronous; the write is not.** The request never runs
  the import: a 4 MB upload can unpack to 64 MiB, and one transaction that
  size must not hold a request open.
- **The row keeps the upload as it came, gzipped**, never the unpacked JSON,
  and drops it (`file` nil) once the job is done or failed. Reads that do not
  run a job omit `file`.
- **Statuses are ints in the model and entity, words on the API**
  (`checked`, which is no job, `queued`, `running`, `done`, `failed`), through switch mappers in
  `mapper`. The ints are stored: never renumber or reuse one. The words are
  the API's: never change one.
- **The worker is cluster safe and survives restarts.** `Parts.Start` runs a
  loop on every node, woken by a ticker of a few seconds and by a kick from
  the node that queued a job. A claim takes the oldest job that is queued, or
  running with `claimed_at` over 5 minutes old (its node died: a running
  job's node moves `claimed_at` every minute), by an
  `UPDATE … WHERE id AND status AND attempts` as read: of nodes claiming at
  once, one wins. Every write that ends a run is guarded the same way, so a
  node whose claim was taken over writes nothing and emails nobody.
- **`attempts` counts claims**, a crashed node's included. A failure of the
  server's own goes back to `queued` while `attempts` is under 3, and waits
  for the next tick; at 3 the job fails and the account is emailed. A run
  cut short by a stop is queued again whatever its attempts.
- **Endings:** done (counts JSON in `result`, an email with the counts),
  refused (every reason in `result`, an email listing them and saying
  nothing was imported), the account gone (`ErrNotFound`: failed, no email),
  failed for good (an email saying nothing was imported). `result` is capped
  by characters, not bytes.
- **Telemetry:** `queued` at the endpoint; `imported`, `refused` and
  `failed` as a job ends; a refusal by core's check at the endpoint counts
  as `refused` too, as does an upload that is not gzip or unpacks too large.
- **No hooks.** A job names only its account; core deletes nothing it
  points at. Imported data never touches Teams or Projects.
- **The daily cap counts job rows**, finished or not, made in the last 24
  hours. Rows are never deleted, apart from a lost race's.
- **Two uploads at once:** each inserts its row, then reads the account's
  active jobs, and drops its own when any other is there. Ids cannot pick
  a winner, since nodes' clocks differ: at worst both are refused, never
  both imported.
- **The web part refuses a file over 4 MB before sending it**, the server's
  body limit; the server's 413 is worded the same.
