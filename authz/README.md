# Authorization

Every request of a signed-in person at the address of an object is checked against the organization the object belongs to: a member of it goes on, and anyone else is told there is no such object.

Everyone is in the [organization](../authn/README.md#organizations) of their own, and what they make belongs to it, so **nothing changes for anyone today**. It is the base for organizations that more than one person is in.

Authorization is an AgentRQ add-on, under the [PolyForm Noncommercial License 1.0.0](../LICENSE.md): free for noncommercial use. For a commercial license, email hi@agentrq.com with the subject "Commercial License for Authorization Add-on".

## Turning it on

It needs the [Sign-in add-on](../authn/README.md) on, which has the organizations. Then turn on **Enabled** in the **Authz** block of the admin config page and restart the server, or set `AGENTRQ_AUTHZ_ENABLED=true` and restart.

Any valid AgentRQ Pro license key runs it, whichever add-ons the key names. It is the key Sign-in runs with.

**Without the Sign-in add-on running, this one does not run either.** Nothing is asked, and the server's own rules hold as before. The server's log and the admin config page say why.

It can be turned off and on again at any time.

## What is checked

An object is a workspace, a machine, a Pano doc, a skill of an account, an event, a workflow, a hook or a hook's registration. Tasks, messages and files follow their workspace, and an agent's session follows its workspace and its machine.

- **The object is the one in the request's address.** Another one named inside a request, such as the workspace a task is copied to, is held to the server's and each add-on's own rules, as before.
- **A refused object is answered as one that does not exist**, so nobody can tell which ids there are.
- **The check comes on top of the server's own rules**, and never lets anyone do more than those do.
- **Root is not asked about.**
- **What people share in [Teams](../teams/README.md) goes on working**, by Teams' own rules.
- **When the check cannot be made**, as when the database does not answer, the request is refused with status 503 and can be tried again.

## At a start

The first start gives every object its owner's organization, all in one transaction, and counts them. After that each new object gets its organization as it is made, also while the add-on is off or not licensed.

Every later start looks for objects without one, such as those an older release made, and removes what is left of deleted ones. A request that meets such an object does the same for its owner, and the log says so once.

If an object would still be without one, the start stops, changes nothing, and gives the reason with the numbers. To start without the check, turn the add-on off.
