<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

# Imports

An import brings the file **Export my data** downloads into an account: its workspaces, their tasks and conversations, memories, presets, Pano docs and settings. The file may come from this server or another, so a person can move to a new server, or merge one account into another.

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

**Settings › Profile › Your Data** shows **Import data** under **Export my data**. Pick the `.json.gz` file Export my data downloaded, as it is: don't unpack it. The page sends it at once, and the server checks it before answering:

- **Your import has started.** The file passed every check. It is imported in the background, and you get an email when it is done, with what came in.
- **This file cannot be imported**, with a list of every problem. Nothing was queued; fix what the list names (a memory or preset whose name your account already uses for another, say), or export again, and import once more.
- Any other refusal shows as a message: a file that is not the gzipped export, one that unpacks to more than 64 MiB, an import already running, or the daily cap reached, with when you can try again.

The page refuses a file over 4 MB before sending it: the server takes no larger request.

### What comes in

Every row is new, with a new id, and is your account's. The export's supervisor workspace merges into yours: its memories and presets join yours. Tasks that were still open come in blocked, so no agent takes old work up by itself. An import tells nothing as it writes: no event fires, so no trigger, webhook or hook runs. Teams, their projects and issues are not part of an export, and an import never touches them. Attachments and skill files are not in an export either.

The import is one transaction: all of it comes in, or none of it. The server checks the file again as it imports it, against the account as it is then; if something changed meanwhile and the file no longer fits, nothing comes in and the email lists every reason.

## The API

```http
POST /api/v1/account/import
Content-Type: application/gzip

<the bytes of agentrq-export-YYYY-MM-DD.json.gz>
```

| Status | Body | When |
|---|---|---|
| `202` | `{"id", "status": "queued", "counts": {"workspaces", "tasks", "messages", "memories", "presets", "panoDocs", "settings"}}` | Checked and queued; `counts` is what it will bring in. |
| `422` | `{"error": {"message", "code"}, "reasons": []}` | Not gzip, a corrupt gzip, or more than 64 MiB unpacked. |
| `422` | `{"error": {"message", "code"}, "reasons": ["…", …]}` | The file, or the account, has problems: `reasons` lists every one. |
| `409` | `{"error": {"message", "code"}, "reasons": []}` | The account has an import queued or running. |
| `429` | `{"error": {"message", "code"}, "reasons": []}`, `Retry-After` | The account reached `maxImportsPerDay`; `Retry-After` is the seconds until the next is taken. |
| `404` | `{"error": {"message", "code"}, "reasons": []}` | The account is gone. |

A job's `status` is `queued`, `running`, `done` or `failed`; these words never change.

## Behaviour

- **One import at a time per account.** A second upload while one is queued or running is refused with 409. Two uploads at the very same moment are both checked; each steps back when it sees the other, so at worst both are refused and the person tries again. A file is never imported twice.
- **The daily cap** counts the imports an account started in the last 24 hours, finished or not. An upload refused at once is not counted.
- **The work survives restarts, and any instance does it.** Each instance looks for queued imports every few seconds, and the one that took the upload is woken at once. Of instances reaching for the same import, one gets it. A running import is kept by its instance's heartbeat every minute; one whose instance stopped mid-way is taken by another 5 minutes after its last heartbeat. Nothing of it was written, as an import is one transaction.
- **A failure of the server's own is tried 3 times** in all, a few seconds apart. Then the import fails, and the account is emailed that nothing was imported.
- **Emails** are plain text: done, with the counts; refused, with every reason and that nothing was imported; failed, saying nothing was imported. They are sent when the server sends email. An account deleted before its import ran is sent nothing.
- **The upload is kept only until its import ends**, done or failed; the job's row stays, with what came in or why it failed, so the daily cap can count it.
