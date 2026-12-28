# Authorization

Every request of a signed-in person at the address of an object is checked against the organization the object belongs to: a member of it goes on, and anyone else is told there is no such object.

Everyone is in the [organization](../authn/README.md#organizations) of their own, and what they make belongs to it, so **nothing changes for anyone today**. It is the base for organizations that more than one person is in.

Authorization is an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email license@agentrq.com with the subject "Commercial License for Authorization Add-on".

## Turning it on

It needs the [Sign-in add-on](../authn/README.md) on, which has the organizations. Then turn on **Enabled** in the **Authorization** block of the admin config page and restart the server, or set `AGENTRQ_AUTHZ_ENABLED=true` and restart.

Any valid AgentRQ Pro license key runs it, whichever add-ons the key names. It is the key Sign-in runs with.

**Without the Sign-in add-on running, this one does not run either.** Nothing is asked, and the server's own rules hold as before. The server's log and the admin config page say why.

It can be turned off and on again at any time.

## What is checked

An object is a workspace, a machine, a Pano doc, a skill of an account, an event, a workflow, a hook or a hook's registration. Tasks, messages and files follow their workspace, and an agent's session follows its workspace and its machine.

- **The object is the one in the request's address.** Another one named inside a request, such as the workspace a task is copied to, is held to the server's and each add-on's own rules, as before.
- **A refused object is answered as one that does not exist**, so nobody can tell which ids there are. One that does not exist is refused too, on every route, so it gets the same answer whatever the rest of the request holds.
- **The check comes on top of the server's own rules**, and never lets anyone do more than those do.
- **Root is not asked about.**
- **What people share in [Teams](../teams/README.md) goes on working**, by Teams' own rules.
- **When the check cannot be made**, as when the database does not answer, the request is refused with status 503 and can be tried again.

## At a start

The first start gives every object its owner's organization, all in one transaction, and counts them. After that each new object gets its organization as it is made, also while the add-on is off or not licensed.

**If the first start cannot give every object its organization, the server does not start.** Nothing is changed, and the error gives the reason with the numbers. The next start is the first again. To start without the check, turn the add-on off.

**A later start never stops for this.** It repairs by itself:

- **An object without an organization**, such as one an older release made: it gets its owner's.
- **An object in an organization its owner is not in**: it gets its owner's.
- **What is left of an object that is gone.**

A request that meets one of the first two does the same for all its owner's objects, and the log says so.

What it cannot repair, it leaves, and the server starts. The log then has one error line with how many objects there are and how many have their organization, and what to look for: a trigger, a rule or a constraint of your own on the table `addon_authz_relations`. Remove it and restart the server. Meanwhile everyone can go on making and deleting what is theirs, and each time the database refuses is one more error line. A check of yours that is deferred to the commit is the exception: what it refuses is not made or deleted at all.

**Until then nobody gets an object that is not theirs.** Such an object goes by its owner: the owner, and who is in the owner's own organization, can open it, and to anyone else it does not exist.
