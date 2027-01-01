// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// What the list of those without a subscription says.
import { withClock } from '../../agentrq/frontend/src/composables/useTimeFormat'

export const REASONS = {
  payment: 'Opened the payment page, not finished',
  noPlan: 'Signed up, no plan',
  trialEnds: 'Trial ends within 3 days',
  trialIdle: 'In the trial, no agent ever connected',
}

const AGAIN = 14 * 24 * 60 * 60 * 1000

/** A day and its time, short, with the year. */
export const when = (at) => new Date(at).toLocaleString('en-US', withClock({ month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit' }))

/** Who an admin's id is: their address, or the superadmin, who has none; '' while that is not known. */
export const adminSays = (id, admins) => (admins ? admins.find((a) => a.id === id)?.email ?? 'the superadmin' : '')

/** When and by whom something was done: "Jan 2, 2027, 9:30 AM by ada@example.com". */
export function doneSays(at, by, admins) {
  const who = adminSays(by, admins)
  return `${when(at)}${who && ` by ${who}`}`
}

/** Whether somebody wrote to them in the last 14 days. */
export const recently = (at) => !!at && Date.now() - new Date(at) < AGAIN

/** Each reason a row is there for, in words, with since when. */
export const reasonsSay = (lead) => lead.reasons.map(({ reason, since }) => (reason === 'trialEnds' ? `Trial ends ${when(lead.trialEndsAt)}` : `${REASONS[reason]}, since ${when(since)}`))
