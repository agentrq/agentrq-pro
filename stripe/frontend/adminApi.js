// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The plans, over the admins' API. Every answer is all of them as they are now:
// { plans, undecided, reopened, waiting, unknownPrice, canceled }, or null once the admin session has ended.
import { ADMIN_BASE_URL } from '../../agentrq/frontend/src/api'

const NOT_SAVED = 'The server could not confirm the save. Go back to the plans to see what is stored.'

async function ask(path, method, body, fallback, waits = method === 'GET') {
  const res = await fetch(`${ADMIN_BASE_URL}/addons/stripe${path}`, {
    method, ...(body && { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  }).catch((e) => {
    // A page's read waits for a server that is away, which it knows by this.
    if (waits) throw e
    // The browser's own words for a lost connection say nothing of the plan.
    throw new Error(fallback)
  })
  if (res.status === 401) return null
  if (res.ok) return res.json()
  const answer = await res.json().catch(() => null)
  // A 5xx says only "internal server error", which is worth less than this.
  const said = res.status < 500 && answer?.error?.message
  throw Object.assign(new Error(said || fallback), { status: res.status, field: answer?.field })
}

export const fetchPlans = () => ask('/plans', 'GET', null, 'Failed to load the plans')

// A new plan is a draft. A save is refused, with 409, when somebody else saved
// the plan since it was read, or when more organizations stop working with it on
// sale than `warned`, the number the admin was told, and names the `field` that is wrong, if one is.
export const createPlan = (plan) => ask('/plans', 'POST', plan, NOT_SAVED)
export const savePlan = (plan) => ask(`/plans/${plan.id}`, 'PUT', plan, NOT_SAVED)
// It names the revision that was asked about: one saved since stays.
export const deletePlan = (id, revision) => ask(`/plans/${id}?revision=${revision}`, 'DELETE', null, 'The server could not confirm that the plan is deleted.')

// Gives the organizations that no admin has decided on Free, or no plan. Its
// answer has `decided` too: how many they were. selling is whether the admin
// was told that a plan is on sale, with which those without one stop working:
// refused, with 409, when that is no longer so.
export const decide = (free, selling) => ask('/undecided', 'POST', { free, selling }, 'The server could not confirm it. Reload to see what is stored.')

// Whose subscription ended, those that are deleted first: { organizations: [{ id,
// name, admins, endedAt, deletesAt, wouldDeleteAt, confirmed, deletedAt }], count, deletes }. admins are the admins'
// email addresses, count is all there are, and
// deletes whether the data of any is deleted. deletesAt is null until an admin
// of it was told by email. While nothing is deleted, wouldDeleteAt is the date it
// would have been, and confirmed whether Stripe said then that it is over.
export const fetchCanceled = () => ask('/canceled', 'GET', null, 'Failed to load the cancelled organizations')

// How much of one of them would be deleted now: { workspaces, tasks, files,
// others }, others being all other records. It can take seconds.
export const fetchContents = (id) => ask(`/canceled/${id}/contents`, 'GET', null, 'It could not be counted. Try again.', false)

const UNSURE = 'The server could not confirm it. Reload to see what is stored.'

// Who has the Free plan, when it ends and when the data of whoever has no plan
// then is deleted: { organizations, kept, endings: [{ endsAt, deletesAt,
// organizations, untold }], ended, deleted, mail, selling }. kept are those that
// are exempt, ended those whose plan has ended, by deletesAt, and deleted how many
// had their data deleted. A deletesAt that is not there is never. untold is how
// many no email went to so far. Only where the server sends email (mail) and a
// plan is on sale (selling) can there be a date for the data.
export const fetchFree = (name) => ask('/free', 'GET', null, `Failed to load the end of ${name}`)
// Has it end at endsAt, and the data be deleted at deletesAt, or go on without
// either, for the organization, for those that have the dates was and wasDeletes,
// or for all. The answer has `changed` too: how many.
export const endFree = ({ endsAt, deletesAt, organizationId, was, wasDeletes }) => ask('/free', 'PUT', { endsAt, deletesAt, organizationId, was, wasDeletes }, UNSURE)
// Has the data be deleted at deletesAt, or stay, of those whose plan has ended
// and that have the date was, or none. It answers as endFree does.
export const deleteFree = ({ deletesAt, was }) => ask('/free/deletion', 'PUT', { deletesAt, was }, UNSURE)
// Exempts an organization from both, with Free if it has no plan, or not any
// more. It answers as endFree does.
export const keepFree = (organizationId, keep) => ask('/free/keep', 'PUT', { organizationId, keep }, UNSURE)
// Up to `most` of those that have Free or had it, those first whose data is deleted
// first. It is the whole list each time, not a page of it: whose data was deleted
// goes to its end, and a page would miss those that moved up. It has
// { organizations: [{ id, name, admins, status, kept, endsAt, deletesAt, deletedAt }], count }.
export const fetchFreeOrganizations = (most) => ask(`/free/organizations?most=${most}`, 'GET', null, 'Failed to load the organizations')
// The organizations on Free, and those that could get it, that whoever has the
// address is an admin of, as fetchFreeOrganizations has them.
export const findFree = (email) => ask('/free/find', 'POST', { email }, 'The server could not look for it. Try again.')

// Organizations without a subscription that an admin may want to follow up on,
// the latest first, for a reason or '' for all: { organizations: [{ id,
// organization, name, email, since, reasons: [{ reason, since }], trialEndsAt,
// note, contactedAt, contactedBy, done, doneAt, doneBy, unsubscribed, revision }],
// count, page, pageSize, reasons: [{ reason, count }], free, freeName, lacks }.
// standing is where one stands that a search found and that is on no list, '' for
// those that are. contactedBy and doneBy are admins' ids, free is how many have the plan that an
// admin gives, and lacks why nobody can be written to.
export const fetchLeads = (reason, page) => ask(`/follow-up?${new URLSearchParams({ reason, page })}`, 'GET', null, 'Failed to load who to follow up on')
// Who has one of the ids, addresses or names in text: { organizations, as above,
// more, missing: [id], addresses: [{ email, unsubscribed }] }. missing are ids that
// nobody has, and addresses those that no account has.
export const searchLeads = (text) => ask('/follow-up/search', 'POST', { text }, 'The search did not work. Try again.')
// Has somebody get no more of these emails: { id } of an organization above, or
// { email }. Only they can undo it.
export const takeOff = (who) => ask('/follow-up/unsubscribe', 'POST', who, 'The server could not confirm it. Search again to see what is stored.')
// Writes down { note, done, contacted }, what of it is there, and answers the
// organization after it. found says that it was seen on no list. Refused, with 409, when somebody else changed it since.
export const saveLead = (id, change) => ask(`/follow-up/${id}`, 'PUT', change, 'The server could not confirm it. Reload to see what is stored.')
// The email to begin with: { organization, name, email, subject, body, bcc,
// contactedAt, contactedBy, unsubscribed }. found is as above.
export const fetchLetter = (id, found) => ask(`/follow-up/${id}/letter${found ? '?found=1' : ''}`, 'GET', null, 'The email could not be opened. Try again.', false)
// How it looks to whoever gets it: { html }.
export const previewLetter = (id, letter) => ask(`/follow-up/${id}/letter/preview`, 'POST', letter, 'The preview could not be made. Try again.')
// Sends it, once. contactedAt is the one of fetchLetter: refused, with 409, when
// somebody has written to the person since. It answers the organization after it,
// with noCopy: the addresses of bcc that the copy did not reach.
export const sendLetter = (id, letter) => ask(`/follow-up/${id}/letter`, 'POST', letter, 'The server could not confirm that it was sent. Reload the list before you try again: it says whether they were contacted.')
