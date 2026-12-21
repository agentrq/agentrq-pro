<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

# Imports

An import brings the file **Export my data** downloads into an account: its workspaces, their tasks and conversations, memories, presets, Pano docs and settings. The file may come from this server or another: it is meant for a one-time move between AgentRQ Cloud and a self-hosted server, in either direction. Each task comes in once.

Imports are an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email hi@agentrq.com with the subject "Commercial License for Imports Add-on".

## Turning imports on

A server built with this repository's add-ons (its `agentrq-pro` image, or a build after `scripts/link.sh`) lists **Imports** under **Add-ons** on the admin config page. Turn on **Enabled** and restart the server, or set `AGENTRQ_IMPORTS_ENABLED=true` before the block is first created.

| Setting | Environment, before the block is first created | Default | What it does |
|---|---|---|---|
| `enabled` | `AGENTRQ_IMPORTS_ENABLED` | `false` | Turns the add-on on, at the next start. |
| `licenseKey` | `AGENTRQ_ADDONS_IMPORTS_LICENSE_KEY` | empty | The add-on's own license key; empty uses the server's. |
| `maxImportsPerDay` | `AGENTRQ_IMPORTS_MAX_IMPORTS_PER_DAY` | `2` | How many imports one account may start in any 24 hours. 0 is no cap. |

### License key

Imports run only on a server under a licensed edition, `polyform-noncommercial` or `commercial`, chosen on the admin's License tab, with a license key that names this add-on: the server's own key, or one pasted into **License key** in the Imports block of the admin config page (or set as `AGENTRQ_ADDONS_IMPORTS_LICENSE_KEY` before the block is first created). The page refuses a key that is forged or for another add-on. At each start the add-on checks the edition, and that a key, its own first and then the server's, names it and the server's host, and is current or no more than 7 days past its end (the log warns through those days). When the license does not cover it, the add-on stays off, the server starts without it, and its log says why.

## Importing

**Settings › Profile › Your Data** shows **Import data** under **Export my data**, with a line saying what an import brings in. Pick the `.json.gz` file Export my data downloaded, as it is: don't unpack it. The page sends it at once, and the server checks it before answering:

- **This file brings in:** what it would add, by kind; how many records stay as they are; every record it leaves out, and why; and that each task comes in once, so what it leaves out cannot be imported later. Nothing is kept yet. **Import** approves it: the page sends the file again, the server checks it again and queues it, and the page says **Your import has started**. It is imported in the background, and you get an email when it is done, with what came in and what was left out. **Cancel** imports nothing.
- **This file cannot be imported**, with a list of every problem. Nothing was queued; fix what the list names (a memory or preset whose name your account already uses for another, say), or export again, and import once more.
- Any other refusal shows as a message: a file that is not the gzipped export, one that unpacks to more than 64 MiB, an import already running, or the daily cap reached, with when you can try again.

The page refuses a file over 4 MB before sending it: the server takes no larger request.

### What is eligible

The account keeps one time: the export time of the file it imported last. Your first import has none, and brings in everything the file has. After it:

- **A file exported at or before that time is refused whole.** Export again from the source.
- **Of a later file, only what was made after that time comes in:** a task by the time its id was made, a workspace, preset or Pano doc by when it was created, a memory by when it last changed. What is older stays as it is here, even if you deleted it here, and even if the source has new messages on it since.
- **A task or Pano doc already in your account stays as it is.** One whose id another account on this server holds is left out, and said so, without naming that account.
- **A record whose place here cannot be told for sure is left out, and said so:** a task in a workspace from before that time, when the file's tasks already here do not all sit in one of your workspaces; a subtask whose parent is not in your account, or is in another of your workspaces.
- **A newer file with nothing to bring in is refused**, and the time stays as it was.

Because each import moves that time to its file's export time, **every task in a file comes in once or never**: what an import leaves out cannot come in with a later file. Finish your work on the source before taking your final export.

Every id in the file must be one AgentRQ made: written as AgentRQ writes them, and made between 1 March 2026 and the file's export time; a file whose export time is more than an hour past this server's clock, or that has none, is refused.

### What comes in

Tasks and Pano docs keep their ids; every other row is new, with a new id. All are your account's. The export's supervisor workspace merges into yours: its memories and presets join yours. A workspace from before the time above is the one the file's tasks already here are in. Tasks that were still open come in blocked, so no agent takes old work up by itself. An import tells nothing as it writes: no event fires, so no trigger, webhook or hook runs. Teams, their projects and issues are not part of an export, and an import never touches them. Attachments and skill files are not in an export either.

The import is one transaction: all of it comes in, or none of it, and the time above moves with it. The server checks the file again as it imports it, against the account as it is then; if something changed meanwhile and the file no longer fits, nothing comes in and the email lists every reason.

## The API

```http
POST /api/v1/account/import[?confirm=true]
Content-Type: application/gzip

<the bytes of agentrq-export-YYYY-MM-DD.json.gz>
```

| Status | Body | When |
|---|---|---|
| `200` | `{"status": "checked", "counts": {"workspaces", "tasks", "messages", "memories", "presets", "panoDocs", "settings", "unchanged", "skipped": ["…"]}}` | Without `confirm=true`: checked only, for the person to approve. `counts` is what it would bring in; `unchanged` how many records it leaves as they are; `skipped` why it leaves out each record it does. Nothing is kept. |
| `202` | `{"id", "status": "queued", "counts": {…}}` | With `confirm=true`: checked again and queued. |
| `422` | `{"error": {"message", "code"}, "reasons": []}` | Not gzip, a corrupt gzip, or more than 64 MiB unpacked. |
| `422` | `{"error": {"message", "code"}, "reasons": ["…", …]}` | The file, or the account, has problems: `reasons` lists every one. |
| `409` | `{"error": {"message", "code"}, "reasons": []}` | The account has an import queued or running. |
| `429` | `{"error": {"message", "code"}, "reasons": []}`, `Retry-After` | The account reached `maxImportsPerDay`; `Retry-After` is the seconds until the next is taken. |
| `404` | `{"error": {"message", "code"}, "reasons": []}` | The account is gone. |

A job's `status` is `queued`, `running`, `done` or `failed`, and a file only checked is `checked`; these words never change.

## Behaviour

- **One import at a time per account.** A second upload while one is queued or running is refused with 409. Two uploads at the very same moment are both checked; each steps back when it sees the other, so at worst both are refused and the person tries again. A file is never imported twice.
- **The daily cap** counts the imports an account started in the last 24 hours, finished or not. An upload refused at once is not counted.
- **The work survives restarts, and any instance does it.** Each instance looks for queued imports every few seconds, and the one that took the upload is woken at once. Of instances reaching for the same import, one gets it. A running import is kept by its instance's heartbeat every minute; one whose instance stopped mid-way is taken by another 5 minutes after its last heartbeat. Nothing of it was written, as an import is one transaction.
- **A failure of the server's own is tried 3 times** in all, a few seconds apart. Then the import fails, and the account is emailed that nothing was imported.
- **A retry of an import that committed finds it done.** Each run is named by its job, and the account's last import keeps that name: a node that wrote an import, then stopped before it said so, has the next attempt answered with what that import brought in, writing nothing.
- **Emails** are plain text: done, with the counts, what stayed as it was and what was left out; refused, with every reason and that nothing was imported; failed, saying nothing was imported. They are sent when the server sends email. An account deleted before its import ran is sent nothing.
- **The upload is kept only until its import ends**, done or failed; the job's row stays, with what came in or why it failed, so the daily cap can count it.
