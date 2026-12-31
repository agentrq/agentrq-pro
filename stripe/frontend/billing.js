// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// What the Billing tab says of an organization's plan, from the server's answer.
import { orderSays, waitSays } from '../../authn/frontend/words'
import { withClock } from '../../agentrq/frontend/src/composables/useTimeFormat'
import { agentPrice, money, pays, plural, seatPrice } from './money'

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

/** As many seats as another change pays for: those there are, and one for everybody by now. */
export const seatsNow = (b) => Math.max(b.seats, b.people)

const count = (v) => v.toLocaleString('en-US')

/** The seats that are taken: by everybody who is in, and by who is invited, as the Organization tab counts them. */
export const taken = (b) => b.people + (b.invited ?? 0)

/** The fewest seats to change to: invitations hold those there are, and more can be had all the same. */
export const leastSeats = (b) => Math.max(b.people, Math.min(taken(b), b.seats))

/** Why it cannot be fewer, '' where nobody is invited. */
export const heldSays = (b) => (b.invited ? `${plural(b.invited, 'seat is', 'seats are')} held by open invitations: take them back under Organization to have fewer.` : '')

/** Who of those invited can join now, and how many seats there are too few; '' for enough. Seats that go with the next payment are given to nobody. */
export function waitingSays(b) {
  if (!['trial', 'active', 'pastDue'].includes(b.status) || b.seatsUnknown) return ''
  return waitSays({ people: b.people, invited: b.invited ?? 0, seats: b.next?.seats ? Math.min(b.seats, b.next.seats) : b.seats })
}

/** Why somebody invited may have to wait while an order is not paid yet; '' for nobody. */
export const orderedSays = (b) => (b.seatsUnknown ? '' : orderSays({ people: b.people, invited: b.invited ?? 0, ordered: b.ordered }))

/** Why nobody new can join while nobody can say how many seats there are; '' where it is known. */
export function unknownSays(b) {
  if (!b.seatsUnknown) return ''
  return `${b.unknownPrice ? 'What was bought in Stripe is of no plan here' : 'How many seats there are is not known right now'}, so nobody new can join. Whoever is in stays.`
}

/** Who of those invited can join with so many seats; '' where nobody is invited. */
export function joinSays({ people, invited }, seats) {
  if (!invited) return ''
  const free = Math.max(seats - people, 0), are = `${plural(invited, 'person is', 'people are')} invited. With ${plural(seats, 'seat')}`
  if (free >= invited) return `${are} ${invited === 1 ? 'they' : 'all of them'} can join.`
  return free ? `${are} only ${count(free)} of them can join.` : `${are} they can’t join yet.`
}

function seatsTaken(b) {
  const n = taken(b)
  // Who joined before there were seats to buy may have none yet.
  const says = n > b.seats ? `${count(n)} in or invited, ${plural(b.seats, 'seat')}` : `${count(n)} of ${plural(b.seats, 'seat')} taken`
  return b.invited ? `${says}: ${plural(b.people, 'person', 'people')}, ${count(b.invited)} invited` : says
}

/** Whether it can be changed here now; `notice`, `next` or `changing` says why not. */
export const changeable = (b) => ['trial', 'active'].includes(b.status) && !b.unknownPrice && !b.endsAt && !b.next && !b.pendingUntil && !b.changing

/** Why there is no trial here, where an offer has one and the person's is elsewhere; '' otherwise. */
export const trialElsewhereSays = (b) => (b.trialElsewhere && b.offers.some((o) => o.trialDays)
  ? 'The free trial is one for each user, and yours went to another organization, or a page for it is open there. This one subscribes without it.'
  : '')

/** For how many days nothing is paid: one trial for all time. */
export const trial = (b, offer) => (b.trialUsed ? 0 : offer.trialDays)

// The browser's time zones in the United Kingdom, and those that say of no
// place: UTC by its names, and Iceland's, which Firefox gives to hide where it is.
const BRITISH_ZONES = ['Europe/London', 'Europe/Belfast', 'GB', 'GB-Eire']
const NOWHERE = /^(Atlantic\/Reykjavik|(Etc\/)?(UTC|UCT|GMT([+-]?0)?|Universal|Zulu|Greenwich|Unknown))$/

/** Whether the buyer lives in the United Kingdom: what is known of whoever paid before, or else what the time zone says; null where neither does. */
export function british(b, zone = Intl.DateTimeFormat().resolvedOptions().timeZone) {
  if (typeof b.british === 'boolean') return b.british
  if (!zone || NOWHERE.test(zone)) return null
  return BRITISH_ZONES.includes(zone)
}

/** The reminders as the page says them to who lives there, as british has it; '' for none to say. */
export function remindersSaid(told, uk) {
  const said = uk === true ? told?.remindersBritish : uk === false ? told?.remindersElsewhere : null
  return said ?? told?.reminders
}

/** What the order sends of what the page promised: the server's words, and those that stood there. */
const promised = (told, uk) => told && { newPrice: told.newPrice, reminders: told.reminders, remindersShown: remindersSaid(told, uk) }

/** What is bought with an offer, as it is shown: for anything else the server sells nothing. */
export const orderOf = (b, offer, period, seats, uk = british(b)) => ({ planId: offer.id, period, seats, seatAmount: seatPrice(offer, period), agentAmount: agentPrice(offer, period), trialDays: trial(b, offer), planName: offer.name, addsTax: b.addsTax, terms: b.terms, refunds: b.refunds, agreesToRenew: true, renewal: b.renewals?.[period], knowsDeleted: !!b.deletedAt, ...promised(offer.promises?.[period], uk) })

const isPlan = (word) => /^plan$/i.test(word)

/** A plan by its name, as a heading: "Beta plan" is no "Beta plan plan". */
const planTitle = (name = 'Your') => (isPlan(name.split(/\s+/).at(-1)) ? name : `${name} plan`)

/** A plan by its name as it stands after "Your": in quotes where that makes no sentence, by the same rules as in the emails (planCalled in emails.go). */
export function planCalled(name) {
  const words = name.split(/\s+/)
  if (isPlan(words.at(-1))) words.pop()
  return words.length > 2 || words.some(isPlan) || /^(a|an|the|my|our|your)$/i.test(words[0]) ? `plan "${name}"` : planTitle(name)
}

const CANCEL = 'cancel before then under Manage subscription'

/** The heading, and the sentence under it. */
export function headline(b) {
  if (b.unknownPrice) {
    return { title: 'A subscription made in Stripe', says: 'It is none of the plans here, and can only be changed in Stripe. Everything works as before.' }
  }
  if (subscribed(b)) {
    const title = planTitle(b.plan?.name)
    if (b.endsAt) {
      const until = `Cancelled. It works until ${day(b.endsAt)}`
      if (b.status === 'unpaid') return { title, says: 'Cancelled. The open invoice is still to be paid.' }
      if (b.status === 'pastDue') return { title, says: `${until}. The open invoice is still to be paid.` }
      if (paysOn(b)) return { title, says: `${until}, and is paid ${by(b.period)} until then.` }
      return { title, says: `${until}, and nothing more is charged. To keep it, renew it under Manage subscription.` }
    }
    // Said here and nowhere else on the page: when it ends, and how to pay nothing.
    if (b.status === 'trial') return { title, says: `Trial until ${time(b.paidUntil)}. To pay nothing, ${CANCEL}.` }
    return { title, says: b.status === 'active' ? `Active, paid ${by(b.period)}.` : `Paid ${by(b.period)}.` }
  }
  // Not closed: no plan is on sale, or no admin has decided on them.
  const says = b.closed ? '' : 'Everything works without one for now.'
  switch (b.status) {
    case 'undecided':
      return { title: 'No plan needed yet', says: 'Everything works as before.' }
    case 'free':
      return {
        title: planTitle(b.plan?.name),
        says: !b.freeEndsAt ? 'You pay nothing for it.' : `It ends on ${day(b.freeEndsAt)}. Choose a plan before then to go on working. ${b.deletesAt ? `If you have none by ${time(b.deletesAt)}, your data is deleted from then on, and cannot be brought back.` : 'Your data stays.'}`,
      }
    case 'freeEnded':
      return { title: 'No plan', says: `Your ${b.plan ? planCalled(b.plan.name) : 'plan'} has ended. ${says || 'Choose a plan to go on working.'}${b.deletesAt || b.deletedAt ? '' : ' Your data stays, however long you take.'}` }
    case 'ended':
      return { title: 'Cancelled', says: `Your ${b.plan ? `${b.plan.name} ` : ''}subscription ended on ${day(b.endedAt)}. ${says || 'Choose a plan to go on working.'}${b.deletesAt || b.deletedAt ? '' : ' Your data is still here.'}` }
  }
  return { title: 'No plan yet', says: says || 'Choose a plan to start working. Nothing runs until then, and nothing is deleted.' }
}

/** What becomes of the data once the plan ended; '' where it stays. While Free goes on the headline says it. */
export const deletion = (b) => (b.status === 'free' ? '' : b.deletedAt ? `Your data was deleted on ${time(b.deletedAt)}. With a plan you start anew.` : b.deletesAt ? `Your data is deleted from ${time(b.deletesAt)} on, and cannot be brought back. To keep it, choose a plan before then. Each person in your organization can also export their own data before then, in the settings of their account.` : '')

/** The whole number that was typed, from least to most, or null. */
export function whole(text, least, most) {
  const n = /^\d+$/.test(text.trim()) ? Number(text) : -1
  return n < least || n > most ? null : n
}

/** What is wrong with a number outside of those. */
export const wrongNumber = (least, most) => `Give a whole number from ${least.toLocaleString('en-US')} to ${most.toLocaleString('en-US')}.`

/**
 * What somebody has to know before they order, together and in one place, as
 * [label, text, whether it is an amount to pay] each: what is due today, the first
 * payment and those after it, what they pay at least, how it ends, and what the
 * server tells them later, in its own words. Every text holds in every country.
 * now is the time, and back whether Stripe knows them: they may have a credit.
 */
export function orderFacts(offer, period, seats, { days, tax, now, back, uk = null }) {
  const cents = seats * seatPrice(offer, period), amount = `${pays(cents)}${tax}`
  const at = new Date(now)
  at.setDate(at.getDate() + days)
  const month = period === 'year' ? ` That is about ${pays(Math.round(cents / 12))} a month${tax && ', before tax'}.` : ''
  const told = offer.promises?.[period]
  return [
    ['Due today', days ? 'Nothing.' : `${amount}${back ? ', less a credit if you have one' : ''}.`, true],
    ...(days ? [['First payment', `On ${day(at)}, if you start today: ${amount}.`, true]] : []),
    ['After that', `The same every ${period}, until you cancel.${month}`, true],
    ['At least', days ? 'Nothing, if you cancel before the first payment.' : `${amount}, if you cancel before the next payment.`],
    ['To cancel', 'Choose Manage subscription on this page, at any time before a payment.'],
    ['New price', told?.newPrice],
    ['Reminders', remindersSaid(told, uk)],
  ].filter(([, says]) => says)
}

/** Whether a change is paid for at once. After a credit it may be the tax alone. */
export const costsNow = (quote) => Boolean(quote.due || quote.dueTaxed)

/** Whether tax comes on top of a price, as words after it: what Stripe says of the next payment, or that it may. A discount that leaves nothing to tax says nothing of the prices without it. */
export function plusTax(b, payment) {
  if (payment && (payment.taxed || !payment.discounted)) return payment.taxed ? ' + tax' : ''
  return b.addsTax ? ' + tax where it applies' : ''
}

/** What needs doing about a payment, '' for nothing. */
export function notice(b) {
  // What is kept of the payments is of the subscription before.
  if (b.unknownPrice) return ''
  if (b.pendingUntil) return `Your change waits for its payment. Pay the open invoice under Manage subscription until ${time(b.pendingUntil)}, or take the change back.`
  if (b.status === 'pastDue') return 'The last payment did not go through. Everything works while Stripe tries it again. To pay it now, open Manage subscription.'
  if (b.status === 'unpaid') return 'The last payment did not go through, and Stripe has stopped trying. Open Manage subscription and pay the open invoice to go on working.'
  return ''
}

// What a plan allows of a kind of limit: a number, Infinity for all there are,
// or undefined while nothing is limited.
const allowed = (plan, kind) => (plan.limits?.[kind] === 'unlimited' ? Infinity : plan.limits?.[kind] && Number(plan.limits[kind]))

/** How long a plan keeps finished tasks, '' while nothing is said of it. */
export function keptFor(plan) {
  const days = allowed(plan, 'data')
  return days && (days === Infinity ? 'with no time limit' : `for ${plural(days, 'day')}`)
}

// Whether a plan has as many agents as they want. One that says no number has
// the server's, however many people there are.
const endless = (plan) => !plan.agentsIncluded && [undefined, Infinity].includes(allowed(plan, 'agents'))

/** What a plan gives, one line each. */
export function features(plan, period, seats = 1) {
  const sells = mostExtra(plan, period, 1), kept = keptFor(plan)
  const most = allowed(plan, 'agents')
  const agents = plan.agentsIncluded ? `${plural(plan.agentsIncluded, 'active agent connection')} per user${seats > 1 ? `, ${(plan.agentsIncluded * seats).toLocaleString('en-US')} with ${plural(seats, 'seat')}` : ''}` : most === Infinity ? 'As many active agent connections as you want' : most !== undefined && `Up to ${plural(most, 'active agent connection')}`
  return [agents, sells && `Additional agent connections for ${money(agentPrice(plan, period))} ${each(period)} each`, kept && `Finished tasks are kept ${kept}`].filter(Boolean)
}

/** The line of the agents: how many may run, or else those paid for on top, or null. counts is whether the plan does. */
function agentsLine(b, counts, tax) {
  const included = counts ? (b.plan.agentsIncluded ? b.plan.agentsIncluded * b.seats : allowed(b.plan, 'agents')) : undefined
  const extra = b.extraAgents ? paid(b.extraAgents, 'additional agent connection', 'additional agent connections', b.agentAmount, b.period, tax) : ''
  if (included === undefined) return extra ? { label: 'Additional agent connections', value: extra, under: '' } : null
  const label = 'Active agent connections'
  if (included === Infinity) {
    // Extra ones are paid for all the same.
    if (b.activeAgents === undefined) return { label, value: 'No limit', under: extra }
    return { label, value: `${b.activeAgents.toLocaleString('en-US')} active`, under: extra ? `No limit, and ${extra}` : 'There is no limit.' }
  }
  // With others in the organization each has the plan's number for
  // themselves. What is active is one's own alone, and says nothing of how many
  // of the extra ones are free.
  if (b.people > 1) {
    const own = b.activeAgents !== undefined && `You have ${b.activeAgents.toLocaleString('en-US')} active.`
    return { label, value: `${(b.plan.agentsIncluded || included).toLocaleString('en-US')} for each user`, under: [own, extra && `${extra}, shared by everyone.`].filter(Boolean).join(' ') }
  }
  const most = (included + b.extraAgents).toLocaleString('en-US')
  return {
    label,
    value: b.activeAgents === undefined ? `Up to ${most}` : `${b.activeAgents.toLocaleString('en-US')} of ${most} active`,
    under: extra && `${included.toLocaleString('en-US')} included, ${extra}`,
  }
}

const paid = (n, one, many, amount, period, tax) => `${plural(n, one, many)} for ${money(n * amount)} ${each(period)}${tax}`

// The amount is what Stripe says of it, or none: added up here it would be wrong
// for who has a credit or a discount. When a trial ends stands in the headline,
// but not in that of one that is cancelled for later.
function nextPayment(b, payment) {
  const amount = payment && pays(payment.amount, payment.taxed)
  const under = payment?.currency ? `Paid in ${payment.currency}, at the exchange rate of that day.` : ''
  const label = b.status === 'trial' ? 'First payment' : 'Next payment'
  if (b.status === 'trial' && !b.endsAt) return { label, value: amount ? `${amount}, when the trial ends` : 'When the trial ends', under }
  return { label, value: amount ? `${amount} on ${day(b.paidUntil)}` : `On ${day(b.paidUntil)}`, under }
}

/** The button to Stripe's page: '' for who has nothing there to see to. */
export function portalSays(b) {
  if (subscribed(b) || b.unknownPrice) return 'Manage subscription'
  // The invoices of one before stay there. Who only left a checkout has none.
  return b.billed ? 'Invoices' : ''
}

/** What an organization has and pays: [{ label, value, under }]. payment is the next one, null while it is not known. */
export function lines(b, payment) {
  if (!(subscribed(b) || b.status === 'free') || !b.plan || b.unknownPrice) return []
  const out = [], tax = payment ? plusTax(b, payment) : ''
  if (paysNext(b)) out.push(nextPayment(b, payment))
  if (subscribed(b)) {
    out.push({ label: 'Seats', value: seatsTaken(b), under: paid(b.seats, 'seat', 'seats', b.seatAmount, b.period, tax) })
  }
  // While it is not paid the server's own limits count, and nothing is deleted.
  const counts = b.status !== 'unpaid'
  const agents = agentsLine(b, counts, tax), kept = counts && keptFor(b.plan)
  if (agents) out.push(agents)
  if (kept) out.push({ label: 'Finished tasks', value: `Kept ${kept}` })
  return out
}

/** The change that is still to come, for who has `now` seats. */
export function nextSays({ from, plan, period, seats, extraAgents }, now) {
  if (!plan) return `From ${day(from)} it changes to something that was set up in Stripe.`
  return `From ${day(from)} you have ${plan.name} with ${plural(seats, 'seat')}${extraAgents ? ` and ${plural(extraAgents, 'additional agent connection')}` : ''}, paid ${by(period)}.${seats < now ? ' Nobody can be invited to the seats that go.' : ''}`
}

/** What says which change is shown, to take back that one. */
export const waitingOf = (b) => (b.pendingUntil ? { pendingUntil: b.pendingUntil } : { from: b.next.from, priceId: b.next.priceId, seats: b.next.seats, extraAgents: b.next.extraAgents })

/** The most extra agents with a plan in a period: none where they allow nothing more. */
export const mostExtra = (plan, period, seats) => (agentPrice(plan, period) ? room(plan, seats) : 0)
const room = (plan, seats) => (endless(plan) ? 0 : Math.max(plan.agentsMost - plan.agentsIncluded, 0) * seats)

/** The change to another plan or period: the extra agents come along as far as it sells them. */
export const changeTo = (b, plan, period) => ({ planId: plan.id, period, extraAgents: Math.min(b.extraAgents, mostExtra(plan, period, seatsNow(b))) })

/** The most they can have now, at the price that is theirs. Who has more than the plan allows by now keeps them. */
export const mostNow = (b) => Math.max(b.agentAmount ? room(b.plan, seatsNow(b)) : 0, b.extraAgents)

// What extra agents cost with another plan or period: they keep that price, also who buys none yet.
const agentPriceSays = (b, { planId, period }, { agentAmount, recurringTaxed }) =>
  agentAmount && (planId !== b.plan?.id || period !== b.period) ? [`An additional agent connection is ${money(agentAmount)} ${each(period)}${recurringTaxed ? ' + tax' : ''} then.`] : []

// The seats that were asked for, or one more for everybody who joined since.
// With others in the organization a seat's agents are for the person in it.
function seatsSay(b, change, { seats }) {
  if (!change.seats) return seats > b.seats ? [`It is for ${plural(seats, 'seat')}, as many as you are people now. You have paid for ${b.seats.toLocaleString('en-US')} so far.`] : []
  const agents = b.plan?.agentsIncluded
  if (!agents) return []
  if (b.people > 1) return [`Each user has ${plural(agents, 'active agent connection')} of their own, however many seats there are.`]
  return [`${plural(seats, 'seat')} ${seats === 1 ? 'comes' : 'come'} with ${plural(agents * seats, 'active agent connection')}.`]
}

// What becomes of the extra agents with another plan or period.
function agentsSay(b, { planId, period, extraAgents }) {
  const other = planId !== b.plan?.id
  if (!b.extraAgents || (!other && period === b.period)) return []
  if (!extraAgents) return [`Your ${plural(b.extraAgents, 'additional agent connection')} ${b.extraAgents === 1 ? 'does' : 'do'} not come along: none are sold with it.`]
  if (extraAgents < b.extraAgents) return [`Of your ${plural(b.extraAgents, 'additional agent connection')} only ${extraAgents.toLocaleString('en-US')} can come along.`]
  return other ? [`It comes with your ${plural(extraAgents, 'additional agent connection')}.`] : []
}

/** What a quoted change does, one sentence each. */
export function changeSays(b, change, quote, currency = '') {
  const rate = pays(quote.recurring, quote.recurringTaxed, each(change.period))
  // Of the moment it was reckoned at, which may be later than the page behind.
  const short = quote.seats < taken(quote) ? [joinSays(quote, quote.seats)].filter(Boolean) : []
  const agents = [...seatsSay(b, change, quote), ...short, ...agentsSay(b, change), ...agentPriceSays(b, change, quote)]
  if (currency) agents.push(`You pay in ${currency}, each time at the exchange rate of that day.`)
  // A discount can end, and Stripe leaves one for a single payment out of the rate.
  const pay = quote.discounted ? `Stripe estimates ${rate}` : ''
  if (pay) agents.push('There is a discount on your subscription. One for a single payment is not in this estimate, and once a discount ends you pay more.')
  if (!quote.atOnce) return [`Until ${day(quote.from)} everything stays as it is. From then on ${pay || `you pay ${rate}`}. You can take it back until then.`, ...agents]
  const now = costsNow(quote) ? `It counts at once, and you pay ${pays(quote.due, quote.dueTaxed)} now: the new price, less what is left of what you have paid.` : 'It counts at once, and you pay nothing now.'
  return [now, `From ${day(quote.from)} ${pay || `it is ${rate}`}.`, ...agents]
}
