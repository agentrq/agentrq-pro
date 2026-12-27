// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// What the Billing tab says of an organization's plan, from the server's answer.
import { withClock } from '../../agentrq/frontend/src/composables/useTimeFormat'
import { agentPrice, money, plural, seatPrice } from './money'

const DAY = { year: 'numeric', month: 'long', day: 'numeric' }
export const day = (at) => new Date(at).toLocaleDateString('en-US', DAY)
export const time = (at) => new Date(at).toLocaleString('en-US', withClock({ ...DAY, hour: 'numeric', minute: '2-digit' }))

const BY = { month: 'by the month', year: 'by the year' }
const EACH = { month: 'a month', year: 'a year' }
export const by = (period) => BY[period]
export const each = (period) => EACH[period]

/** Whether the plan is one that is paid for, or tried first. */
export const subscribed = (b) => ['trial', 'active', 'pastDue', 'unpaid'].includes(b.status)

// Cancelled for a day after the next payment, as only Stripe's dashboard can:
// it is paid until then.
const paysOn = (b) => !!b.endsAt && !!b.paidUntil && new Date(b.endsAt) > new Date(b.paidUntil)

/** Whether a payment comes when the paid period is over. */
export const paysNext = (b) => subscribed(b) && !b.unknownPrice && b.status !== 'unpaid' && !!b.paidUntil && (!b.endsAt || paysOn(b))

// As many as a change pays for: everybody there is by now.
const everybody = (b) => Math.max(b.seats, b.people)

/** Whether it can be changed here now; `notice`, `next` or `changing` says why not. */
export const changeable = (b) => ['trial', 'active'].includes(b.status) && !b.unknownPrice && !b.endsAt && !b.next && !b.pendingUntil && !b.changing

/** For how many days nothing is paid: one trial for all time. */
export const trial = (b, offer) => (b.trialUsed ? 0 : offer.trialDays)

/** What is bought with an offer, as it is shown: for anything else the server sells nothing. */
export const orderOf = (b, offer, period) => ({ planId: offer.id, period, seats: b.people, seatAmount: seatPrice(offer, period), trialDays: trial(b, offer) })

const planName = (b) => b.plan?.name ?? 'Your'

/** The heading, and the sentence under it. */
export function headline(b) {
  if (b.unknownPrice) {
    return { title: 'A subscription made in Stripe', says: 'It is none of the plans here, and can only be changed in Stripe. Everything works as before.' }
  }
  if (subscribed(b)) {
    const title = `${planName(b)} plan`
    if (b.endsAt) {
      const until = `Cancelled. It works until ${day(b.endsAt)}`
      if (b.status === 'unpaid') return { title, says: 'Cancelled. The open invoice is still to be paid.' }
      if (b.status === 'pastDue') return { title, says: `${until}. The open invoice is still to be paid.` }
      if (paysOn(b)) return { title, says: `${until}, and is paid ${by(b.period)} until then.` }
      return { title, says: `${until}, and nothing more is charged. To keep it, renew it under Card and invoices.` }
    }
    if (b.status === 'trial') return { title, says: `Trial until ${time(b.paidUntil)}.` }
    return { title, says: b.status === 'active' ? `Active, paid ${by(b.period)}.` : `Paid ${by(b.period)}.` }
  }
  switch (b.status) {
    case 'undecided':
      return { title: 'No plan needed yet', says: 'Everything works as before.' }
    case 'free':
      return {
        title: `${planName(b)} plan`,
        says: b.freeEndsAt ? `It ends on ${day(b.freeEndsAt)}. Choose a plan before then to go on working. Your data stays.` : 'You pay nothing for it.',
      }
    case 'freeEnded':
      return { title: 'No plan', says: 'Your free plan has ended. Choose a plan to go on working. Your data is still here.' }
    case 'ended':
      return { title: 'No plan', says: `Your ${b.plan ? `${b.plan.name} ` : ''}subscription ended on ${day(b.endedAt)}. Choose a plan to go on working.` }
  }
  return { title: 'No plan yet', says: 'Choose a plan to start working. Your account and your data stay as they are until then.' }
}

/** What needs doing about a payment, '' for nothing. */
export function notice(b) {
  // What is kept of the payments is of the subscription before.
  if (b.unknownPrice) return ''
  if (b.pendingUntil) return `Your change waits for its payment. Pay the open invoice under Card and invoices until ${time(b.pendingUntil)}, or take the change back.`
  if (b.status === 'pastDue') return 'The last payment did not go through. Stripe tries it again, and everything works until then. Check your card.'
  if (b.status === 'unpaid') return 'The last payment did not go through, and Stripe has stopped trying. Update your card and pay the open invoice to go on working.'
  return ''
}

const paid = (n, one, many, amount, period) => `${plural(n, one, many)} for ${money(n * amount)} ${each(period)}`

/** What is paid and what for: [{ label, value, under }]. payment is the next one in cents, 0 while it is not known. */
export function lines(b, payment) {
  if (!subscribed(b) || !b.plan || b.unknownPrice) return []
  const out = []
  if (paysNext(b)) {
    out.push({ label: b.status === 'trial' ? 'First payment' : 'Next payment', value: payment ? `${money(payment)} on ${day(b.paidUntil)}` : `On ${day(b.paidUntil)}`, under: payment ? 'Tax included.' : '' })
  }
  out.push({ label: 'People', value: paid(b.seats, 'person', 'people', b.seatAmount, b.period) })
  const included = b.plan.agentsIncluded * b.seats
  out.push({ label: 'Active agents', value: `Up to ${(included + b.extraAgents).toLocaleString('en-US')}`, under: b.extraAgents ? `${included.toLocaleString('en-US')} included, ${paid(b.extraAgents, 'extra agent', 'extra agents', b.agentAmount, b.period)}` : `${included.toLocaleString('en-US')} included` })
  return out
}

/** The change that is still to come, in a sentence. */
export function nextSays({ from, plan, period, extraAgents }) {
  if (!plan) return `From ${day(from)} it changes to something that was set up in Stripe.`
  return `From ${day(from)} you have ${plan.name}, paid ${by(period)}${extraAgents ? `, with ${plural(extraAgents, 'extra agent')}` : ''}.`
}

/** What says which change is shown, to take back that one. */
export const waitingOf = (b) => (b.pendingUntil ? { pendingUntil: b.pendingUntil } : { from: b.next.from, planId: b.next.plan.id, period: b.next.period, seats: b.next.seats, extraAgents: b.next.extraAgents })

/** The most extra agents with a plan in a period. */
export const mostExtra = (plan, period, seats) => (agentPrice(plan, period) ? Math.max(plan.agentsMost - plan.agentsIncluded, 0) * seats : 0)

/** The change to another plan or period: the extra agents come along as far as it sells them. */
export const changeTo = (b, plan, period) => ({ planId: plan.id, period, extraAgents: Math.min(b.extraAgents, mostExtra(plan, period, everybody(b))) })

/** The most they can have now. Who has more than the plan allows by now keeps them. */
export const mostNow = (b) => Math.max(mostExtra(b.plan, b.period, everybody(b)), b.extraAgents)

// A change pays for everybody there is by then.
const peopleSay = (b, { seats }) => (seats > b.seats ? [`It is for ${plural(seats, 'person', 'people')}, as many as you are now. You have paid for ${b.seats.toLocaleString('en-US')} so far.`] : [])

// What becomes of the extra agents with another plan or period.
function agentsSay(b, { planId, period, extraAgents }) {
  const other = planId !== b.plan?.id
  if (!b.extraAgents || (!other && period === b.period)) return []
  if (!extraAgents) return [`Your ${plural(b.extraAgents, 'extra agent')} ${b.extraAgents === 1 ? 'does' : 'do'} not come along: none are sold with it.`]
  if (extraAgents < b.extraAgents) return [`Of your ${plural(b.extraAgents, 'extra agent')} only ${extraAgents.toLocaleString('en-US')} can come along.`]
  return other ? [`It comes with your ${plural(extraAgents, 'extra agent')}.`] : []
}

/** What a quoted change does, one sentence each. */
export function changeSays(b, change, quote) {
  const rate = `${money(quote.recurring)} ${each(change.period)}, tax included`
  const agents = [...peopleSay(b, quote), ...agentsSay(b, change)]
  if (!quote.atOnce) return [`Until ${day(quote.from)} everything stays as it is. From then on you pay ${rate}. You can take it back until then.`, ...agents]
  const now = quote.due ? `It counts at once, and you pay ${money(quote.due)} now, tax included: the new price, less what is left of what you have paid.` : 'It counts at once, and you pay nothing now.'
  return [now, `From ${day(quote.from)} it is ${rate}.`, ...agents]
}
