# Authorization: notes for maintainers

> Read before changing the check, the table or the hooks.

- **Every decision is the controller's; the repository is storage**, one read or
  write a method, joined by its `Transaction`. What the server calls in a
  transaction of its own gets the repository `Within` it (`hooks.go`). The
  tests of what the add-on does with a database are at the top folder.
- **`addon_authz_relations` names organizations, never accounts**, so nothing
  moves when an account's id does.
- **The admins' routes are one table**, `internal/controller/admin.go`. A new
  `billing…` route goes there, or a test fails.
- **Being in the object's organization is not enough**: the object is of an
  account of the person's that the request works on, or it is refused: a
  person has one in each organization. With a colleague let through, a
  route that reads its body before it looks for the object tells them which
  ids there are. A role is looked at only on the admins' routes.
- **The owner of an object is an account, and its organization the membership
  whose id that is** (`authn.Memberships`), never one of the person's: a person
  has an account in each organization they are in. By the person instead, a
  first start finds objects without an organization and refuses.
- **`id` is the database's own counter.** A hook runs while the add-on is off,
  without a `Host` to ask for an id.
- **`authz` imports `authn`**, so it registers, builds and starts after it,
  and its hooks run after. `AccountDeleted` counts on that: the organization
  is gone by then.
- **The hooks give nothing to a person without an organization**: a sign-up's
  first workspace is made before it. Their first request about it, or the next
  start, does.
- **Only workspaces, Pano docs and accounts have a hook for their deletion.**
  A relation of another deleted object stays until the next start. It names an
  id that is never used again, so it gives nobody anything.
- **An object without a relation is not refused.** `RelateOwners` (the controller's) relates all
  its owner's at once, so a person of an older release costs one write, not
  one a page. The owner's organization then answers, whether the relation was written or not.
  An object that got none is tried again once a minute, not by every request.
- **What is not there is refused**, as another's object is: an add-on's route
  may read a request before it looks for the object, so only the check can
  answer both alike. What is nobody's, as a built-in hook is, is not refused.
  Nor is a workspace that is gone, for who has a session that names it: the
  server asks about a session by its workspace, and keeps the session.
- **A relation counts only while the object's owner is in its organization.**
  Any other is wrong: the check takes it for none, and the request, or the
  next start, replaces it. So a frozen account's objects lose theirs at a
  start, and get them again at their first request once it is thawed.
- **`addon_authz_fills` has one row once the first fill is complete**, written
  in its transaction. An empty `addon_authz_relations` cannot say it: the hooks
  write to it before. Only without that row does `CatchUp` stop a start.
- **One query a request, and no cache.** The query reads by unique indexes and
  primary keys. A cache would have to hear of a change on every instance.
- **A later start commits batch by batch.** A request that meets an object
  without a relation waits for whoever writes the same row, so one transaction
  over 100,000 objects held people up for over a second.
- **`entity.ObjectTypes` holds every `addon.ObjectType`**; a test fails on one
  left out.
  Their numbers are stored: append, never renumber.
- **`Host.Authorize` is the check for the other add-ons.** There is no second
  one here.
- **A new route needs a name**, its scope, such as `project:read`: the server
  refuses to start without.
