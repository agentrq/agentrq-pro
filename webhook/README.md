# Webhooks

A webhook sends a workspace's events to a URL of yours as they happen: a task created or completed, a message posted, a fork merged, a Pano doc updated. Each event is an HTTP `POST` with a JSON body, signed to the [Standard Webhooks](https://www.standardwebhooks.com) spec, so a receiver can check it came from AgentRQ with any Standard Webhooks library.

Webhooks go **out**. To have an outside service start something in AgentRQ, use [hooks](https://github.com/agentrq/agentrq/blob/main/docs/HOOKS.md) instead.

Webhooks are an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email license@agentrq.com with the subject "Commercial License for Webhooks Add-on".

## Turning webhooks on

A server built with this repository's add-ons (its `agentrq-pro` image, or a build after `scripts/link.sh`) lists **Webhook** under **Add-ons** on the admin config page. Turn on **Enabled** and restart the server, or set `AGENTRQ_WEBHOOKS_ENABLED=true` before the block is first created.

### License key

Webhooks run only on a server under a licensed edition, `polyform-noncommercial` or `commercial`, chosen on the admin's License tab, with a license key that names this add-on: the server's own key, or one pasted into **License key** in the Webhook block of the admin config page (or set as `AGENTRQ_ADDONS_WEBHOOKS_LICENSE_KEY` before the block is first created). The page refuses a key that is forged or for another add-on. At each start the add-on checks the edition, and that a key, its own first and then the server's, names it and the server's host, and is current or no more than 7 days past its end (the log warns through those days). The server's key is always of the server's edition; an add-on's own key may differ: a commercial one covers either edition, a noncommercial one only a noncommercial server. When the license does not cover it, the add-on stays off, the server starts without it, and its log says why.

## Adding a webhook

Open the workspace's settings and choose the **Webhooks** tab, then **Add webhook**. Give it:

- **URL**: where to send events, a full `https://` (or `http://`) URL. Leave out any user name, password and `#fragment`: the signature is how a receiver knows the request is genuine.
- **Description**: optional, to tell your webhooks apart.
- **Events**: every event, a whole group such as all `task.*` events, or single events. A group or **All events** also takes events added to AgentRQ later.

A workspace holds up to 10 webhooks. A fork's events go to its parent's webhooks, and a fork's settings page shows them read-only. An event from a fork carries the parent's id as `data.workspaceId`, and the fork's as `data.forkId`; the parent's own events have no `forkId`.

Resetting a workspace's id keeps its webhooks. From then on their events carry the new id, those still waiting to be sent or retried included. That includes a reset made while the server ran without the add-on: the webhooks follow at the next start with it.

### The endpoint check

Before a webhook is saved, AgentRQ checks your endpoint. It sends a signed `webhook.verification` event carrying a random `challenge`, and waits up to 10 seconds. Your endpoint must answer with a 2xx status and send the challenge back, either as the whole body or as `{"challenge": "…"}`. If it doesn't, nothing is saved and the form shows what the endpoint answered.

The same check runs when you turn a webhook back on and when you change the URL of one that's on. Checks are rate limited, because each one makes the server call a URL you chose: a few a minute per account and 20 an hour per workspace. Over the limit, wait a minute and try again.

The Webhooks tab shows a receiver you can copy, which verifies the signature and answers the check.

## Moving an account to another server

The export of an account holds the webhooks of its workspaces: URL, description and events. **It never holds a signing secret.** The delivery log stays behind too. A URL is in the file as you typed it, so keep the file safe if one carries a token of its own.

An import adds them to the same workspaces on the new server, each with a new secret and switched off. For each one:

1. Open it in the workspace's **Webhooks** tab, **Reveal** its secret, and give it to your receiver.
2. Turn the webhook on. That checks the endpoint, as for a new one.

The old server keeps sending, signed with the old secret, until you turn its webhook off or delete it there.

A webhook the new server would refuse if you typed it is left out, and the check before the import says why: one that points at the server's own machine, an `http://` URL where private networks aren't allowed, or one past the 10 a workspace may have. Before you approve, the check shows each webhook's URL and description, as your supervisor can read both. The email after it, and the reasons why one is left out, never have a URL. Importing the same file again adds nothing.

## What a delivery looks like

```http
POST /agentrq HTTP/1.1
Content-Type: application/json
webhook-id: msg_2bX9…
webhook-timestamp: 1765263929
webhook-signature: v1,K3Xh…

{"type":"task.completed","timestamp":"2026-12-09T07:05:29Z","data":{…}}
```

- `type` is the event's name.
- `data` is the resource as the REST API returns it, with who made the change and where it came from. It never carries a secret, a task's whole conversation or a Pano doc's markdown.
- A delivery carries what happened when the event fired, so a retry sends the same body, not the resource as it is now.
- `webhook-id` stays the same across retries, so a receiver can drop duplicates.
- A delivery is at most 1 MiB. An event's snapshot is far smaller; a larger one is never sent, and its delivery says *no answer*.

## Checking the signature

Each webhook has its own **signing secret** (`whsec_…`). **Reveal** shows it on the webhook's page. Give it to your receiver and verify every request with a Standard Webhooks library, or by hand: compute an HMAC-SHA256 of `<webhook-id>.<webhook-timestamp>.<body>` with the base64-decoded part of the secret after `whsec_`, and compare it with each `v1,` entry in `webhook-signature`. Refuse a timestamp more than five minutes off.

**Rotate** makes a new secret. For the next day the old one signs every delivery beside the new one, so you can switch your receiver over without missing an event.

## Retries, and a webhook that keeps failing

A delivery succeeds when your endpoint answers 2xx within 15 seconds. AgentRQ never follows a redirect. A failed delivery is retried after 5 seconds, 5 minutes, 30 minutes, 2 hours, 5 hours and 10 hours, about 18 hours in all. A delivery waiting for a retry survives a restart of the server, and goes out when it was due.

AgentRQ sends a webhook at most 2 deliveries at once, so a slow endpoint holds up only its own. If one has more than 256 deliveries waiting, the next waits its turn and is sent later; that uses up none of its retries.

If every delivery to a webhook fails for a whole day, AgentRQ turns the webhook off and emails the workspace's owner. Any successful delivery resets that clock, and so does a quiet spell: failures more than 12 hours apart don't add up. Turn it back on from its page once the endpoint is fixed, and its endpoint is checked again.

## Several servers on one storage folder

Servers that share a storage folder, as instances on one volume or the old and new server of a rolling restart do, each keep their waiting deliveries in a folder of their own in it and take over within seconds what a stopped or crashed one left, so as long as the folder supports file locks between them, sharing it loses no delivery and sends none twice, beyond what a crash just after a send can on one server too: drop a `webhook-id` you have seen.

Before the first start of this version on a shared folder, stop the servers that run an older one, which would read the same files. Before going back to an older version, stop every server cleanly, so the waiting deliveries are back where it looks; after a crash, start this version once and stop it first.

## The delivery log

A webhook's page lists the last 3 days of deliveries, one line each: the event, whether it's pending, succeeded or failed, the HTTP status your endpoint last answered (or *no answer*, for a timeout or a network error), and when it fired. A delivery whose webhook was turned off before its turn is *skipped*: it was never sent. AgentRQ doesn't store your endpoint's responses. A payload is kept only until its last attempt, and is deleted with its webhook, so a delivery can't be sent again by hand. **Send test event** sends a `webhook.tested` event, to try a receiver without waiting for real work.

## Agents

Your **supervisor** manages a workspace's webhooks through its `webhook` tool, naming the workspace: it lists the events a webhook may be sent, and lists, adds, changes, tests and deletes webhooks, and reads their delivery log. Adding one runs the same endpoint check as the page, and its answer carries the signing secret, once; after that only the page shows it. A workspace's own agents have no such tool: they never change where their workspace's events go.

## Events

| Group | Events |
|---|---|
| Tasks | `task.created`, `task.updated`, `task.titleUpdated`, `task.blockersUpdated`, `task.completed`, `task.approved`, `task.rejected`, `task.deleted`, `task.forked`, `task.scheduledRunCreated`, `task.allowAllCommandsToggled` |
| Messages | `message.created`, `message.updated` |
| Workspace | `workspace.updated`, `workspace.deleted`, `workspace.idReset`, `workspace.forked`, `workspace.merged`, `workspace.shared`, `workspace.siteShared`, `workspace.siteUnshared`, `workspace.gitSyncUpdated`, `workspace.gitSyncPushed` |
| Pano | `pano.created`, `pano.updated`, `pano.deleted`, `pano.commented`, `pano.linked`, `pano.fileAttached` |
| Skills | `skill.enabled`, `skill.disabled` |
| Presets | `preset.created`, `preset.updated`, `preset.deleted` |
| Agent sessions | `session.created`, `session.started`, `session.resumed`, `session.inputRequested`, `session.refused`, `session.ended`, `session.killed` |

The Webhooks tab lists each event with a line on when it fires. The full list is also at `GET /api/v1/webhooks/eventTypes`.

## Where a webhook may send

A webhook can never point at `localhost`, any other loopback address, the server's own addresses or a link-local address such as a cloud's metadata service. Those are the server's own machine, so it's refused when you save the webhook and again for every delivery, whatever the name resolves to. To try a receiver running on your laptop, expose it with a tunnel and use the tunnel's public URL.

A self-hosted server also refuses private networks (`10.0.0.0/8`, `192.168.0.0/16` and the like), so a webhook can't be used to reach machines behind the server. To send to a receiver on your own network, turn on **Allow private networks** in the Webhook block of the admin config page (or set `AGENTRQ_WEBHOOKS_ALLOW_PRIVATE_NETWORKS=true` before the server's first start).
