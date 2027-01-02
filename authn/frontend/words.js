// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// How the add-on's pages write what the server answers.

const DAY_MS = 24 * 60 * 60 * 1000

/** A plan or a role as a person reads it: admin is Admin. */
export const named = (word) => word.charAt(0).toUpperCase() + word.slice(1)

/** A date, as "Jan 3, 2027". */
export const dayOf = (at) => new Date(at).toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' })

/** How long an invitation still counts. */
export function expiresIn(at, now = Date.now()) {
  const days = Math.ceil((new Date(at).getTime() - now) / DAY_MS)
  return days > 1 ? `expires in ${days} days` : 'expires within a day'
}

/** A person by their name, or their address. */
export const personName = (p) => p.name || p.email

/** The answer to a yes that lets nobody in, whatever the reason: controller.ErrNotNow. */
export const NOT_NOW = 'You can’t join right now: ask the person who invited you whether there is a free seat. Your invitation stays open.'

/** How many of a thing, as "1 agent" and "3 agents". */
export const amount = (n, one) => count(n, one, `${one}s`)

const count = (n, one, many) => `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`

/**
 * Who of those invited can join, and how many seats there are too few, for the
 * admins; '' where there are enough. `people` are those who are in.
 */
export function waitSays({ people, invited, seats }) {
  const short = people + invited - seats
  if (!invited || short <= 0) return ''
  const free = Math.max(seats - people, 0)
  const are = count(invited, 'person is', 'people are'), more = count(short, 'more seat is', 'more seats are')
  if (!free) return `${are} invited, and no seat is free: they can’t join yet. ${more} needed.`
  return `${are} invited, and ${count(free, 'seat is', 'seats are')} free: the first ${free === 1 ? '' : `${free.toLocaleString('en-US')} `}to say yes can join. ${more} needed for everybody.`
}

/** A server's refusal as a sentence: they are written without the capital and the period. */
export const sentence = (said) => `${named(said)}${/[.!?]$/.test(said) ? '' : '.'}`

/** Why somebody invited may have to wait while an order is not paid yet; '' where there is none, or where it is for everybody. */
export function orderSays({ people, invited, ordered }) {
  if (!ordered || !invited || people + invited <= ordered) return ''
  return `An order for ${count(ordered, 'seat', 'seats')} is open on Stripe’s page. Until it is paid or runs out, no more than ${count(ordered, 'person', 'people')} can be in.`
}
