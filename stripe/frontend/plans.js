// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The admins' page of the plans, without its drawing: a plan as its form has
// it, with every number as the text that is typed, and back.
import { withClock } from '../../agentrq/frontend/src/composables/useTimeFormat'
import { money, plural } from './money'

export const STATES = { given: 'Given by an admin', draft: 'Draft', onSale: 'On sale', offSale: 'Not on sale' }

/** What a new plan starts with. */
export const NEW = { id: 0, name: '', description: '', state: 'draft', position: 0, trialDays: 0, agentsIncluded: 0, agentsMost: 0, seatMonth: 0, seatYear: 0, agentMonth: 0, agentYear: 0, revision: 0, organizations: 0, missing: false }

const DEFAULT = '__DEFAULT__', UNLIMITED = 'unlimited'
const PRICES = ['seatMonth', 'seatYear', 'agentMonth', 'agentYear']
const NUMBERS = ['position', 'trialDays', 'agentsIncluded', 'agentsMost']
// The Limits add-on's own bounds.
const MOST = 1000000

/** The limits a plan can have of its own: how many agents it has is said by the plan. */
export const kindsOf = (limits) => (limits?.kinds ?? []).filter((k) => k.key !== 'agents')

const number = (n) => (n === Infinity ? 'unlimited' : n.toLocaleString('en-US'))
const text = (n) => (n ? String(n) : '')
const own = (limits, id, kind) => limits.plans?.find((p) => p.id === id)?.limits.find((l) => l.kind === kind)

/** The form of a plan, with its limits from the Limits add-on's answer; null while that is off. */
export function toForm(plan, limits) {
  const form = { ...plan, limits: {} }
  for (const f of NUMBERS) form[f] = text(plan[f])
  for (const f of PRICES) form[f] = text(plan[f] / 100)
  for (const { key } of kindsOf(limits)) {
    const value = own(limits, plan.id, key)?.value ?? DEFAULT
    form.limits[key] = value === DEFAULT ? { how: 'default', number: '' } : value === UNLIMITED ? { how: 'unlimited', number: '' } : { how: 'number', number: value }
  }
  return form
}

/** A copy to change and save as another plan, with what is typed in form. */
export const copyOf = (form) => ({
  ...form, id: 0, revision: 0, organizations: 0, state: 'draft', missing: false, name: `${form.name.trim().slice(0, 59)} copy`,
  limits: Object.fromEntries(Object.entries(form.limits).map(([k, l]) => [k, { ...l }])),
})

/** What the form says, { plan, errors }: an error for each field that is wrong, by its name, `limit-machines` for a limit. */
export function fromForm(form, kinds) {
  const plan = { ...form, name: form.name.trim(), description: form.description.trim() }, errors = {}
  delete plan.limits
  for (const f of NUMBERS) {
    const typed = form[f].trim()
    if (!/^\d*$/.test(typed) || Number(typed) > MOST) errors[f] = 'Type a whole number in digits only, or leave it empty.'
    plan[f] = Number(typed)
  }
  if (/^0+$/.test(form.agentsIncluded.trim())) errors.agentsIncluded = 'Type a number from 1, or leave it empty for the system default.'
  for (const f of PRICES) {
    const typed = form[f].trim()
    if (!/^(\d+(\.\d{1,2})?)?$/.test(typed)) errors[f] = 'Type an amount as 20 or 20.50, or leave it empty.'
    plan[f] = Math.round(Number(typed) * 100)
  }
  // Without extra ones to pay for nobody has more than are included.
  const extra = plan.agentMonth || plan.agentYear
  if (!extra) plan.agentsMost = form.state === 'given' ? plan.agentsIncluded : Math.max(plan.agentsMost, plan.agentsIncluded)
  else if (!errors.agentsMost && plan.agentsMost <= plan.agentsIncluded) errors.agentsMost = 'Additional agent connections have a price, so say how many a user can have with them.'
  for (const { key, least } of kinds) {
    const { how, number } = form.limits[key], n = number.trim()
    if (how === 'number' && (!/^\d+$/.test(n) || Number(n) < least || Number(n) > MOST)) errors[`limit-${key}`] = `Type a whole number from ${least} to ${MOST} in digits only.`
  }
  return { plan, errors }
}

const valueOf = ({ how, number }) => (how === 'number' ? String(Number(number)) : how === 'unlimited' ? UNLIMITED : DEFAULT)

/** The limits that differ, as the Limits add-on takes them. */
export const limitChanges = (form, was, kinds) =>
  kinds.map(({ key }) => ({ kind: key, value: valueOf(form.limits[key]), was: valueOf(was.limits[key]) })).filter((c) => c.value !== c.was)

/** Whether anything of the plan itself differs. */
export const planChanged = (plan, was) => Object.keys(plan).some((f) => plan[f] !== was[f])

const amount = (value) => (value === undefined || value === UNLIMITED ? Infinity : Number(value))
const systems = (limits, kind) => amount(limits.defaults.find((d) => d.kind === kind)?.value)
/** What a value comes to: the system's where the plan has none. */
const comesTo = (limits, kind, value) => (value === DEFAULT ? systems(limits, kind) : amount(value))

/** What the system default of a kind is, for the field's help. */
export const defaultSays = (limits, { key, unit }) => {
  const n = systems(limits, key)
  // A unit is a plural, "days".
  return `The system default is ${number(n)}${unit && n < Infinity ? ` ${n === 1 ? unit.replace(/s$/, '') : unit}` : ''}.`
}

/** What is less by now, but for what is deleted by its age: [{ key, label, value, from, to }]. */
export function lowered(form, was, plan, before, limits) {
  const out = limitChanges(form, was, kindsOf(limits).filter((k) => !k.deletes))
    .map((c) => ({ key: c.kind, value: c.value, label: limits.kinds.find((k) => k.key === c.kind).label, from: comesTo(limits, c.kind, c.was), to: comesTo(limits, c.kind, c.value) }))
    .filter((l) => l.to < l.from).map((l) => ({ ...l, from: number(l.from), to: number(l.to) }))
  const old = before.agentsIncluded, now = plan.agentsIncluded, system = systems(limits, 'agents')
  // Without a number of its own it is the system default, for each person too.
  if (old && now ? now < old : old ? system < old : now && now < system) {
    const each = (n) => number(n || system) + ((n || system) < Infinity ? ' per user' : '')
    out.unshift({ key: 'agents', value: String(now), label: 'Active agent connections', from: each(old), to: each(now) })
  }
  return out
}

/** What a dialog says of finished tasks that go after `days`. */
export const deletesFrom = (from, days) => `${from}, every finished task that nobody touched for ${days === 1 ? 'a day' : `${number(days)} days`} is deleted, with its messages and files`
/** When a new number of days begins to delete: after a day. */
export const fromTomorrow = () => `From ${new Date(Date.now() + 24 * 60 * 60 * 1000).toLocaleString('en-US', withClock({ month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }))} on`

/**
 * After how many days those that get Free lose finished tasks which they keep
 * now, 0 for none. keepsAll is whether any keeps everything, as without a plan.
 */
export function freeKeeps(limits, plans, keepsAll) {
  const free = plans.find((p) => p.state === 'given'), kind = limits?.kinds.find((k) => k.deletes)
  if (!free || !kind) return 0
  const days = comesTo(limits, kind.key, own(limits, free.id, kind.key)?.value ?? DEFAULT)
  return days < (keepsAll ? Infinity : systems(limits, kind.key)) ? days : 0
}

/** What it says where a plan that is paid for keeps something for less time than Free, '' otherwise. */
export function keepsLess(form, kind, limits, plans) {
  const free = plans.find((p) => p.state === 'given'), l = form.limits[kind.key]
  if (!kind.deletes || form.state === 'given' || !free || (l.how === 'number' && !/^\d+$/.test(l.number.trim()))) return ''
  const mine = comesTo(limits, kind.key, valueOf(l)), theirs = comesTo(limits, kind.key, own(limits, free.id, kind.key)?.value ?? DEFAULT)
  if (mine >= theirs) return ''
  return `${free.name} keeps them ${theirs === Infinity ? 'with no time limit' : `for ${plural(theirs, 'day')}`}, which is longer.`
}

/** A plan's prices in the list. */
export const prices = (p) => [p.seatMonth && `${money(p.seatMonth)} a month`, p.seatYear && `${money(p.seatYear)} a year`].filter(Boolean).join(', ') || 'No price'

const date = (at) => new Date(at).toLocaleDateString('en-US', { year: 'numeric', month: 'short', day: 'numeric' })

/** Whose organization it is, since when it is cancelled, and what becomes of its data: { who, ended, data, dated }. dated is whether there is a date for that. */
export const canceledSays = (o, deletes) => ({
  who: `${o.admins[0] ?? 'No email address'}${o.admins.length > 1 ? ` and ${o.admins.length - 1} more` : ''}`,
  ended: `Ended on ${date(o.endedAt)}`,
  dated: !!(o.deletesAt || o.wouldDeleteAt),
  data: o.deletedAt ? `Deleted on ${date(o.deletedAt)}` : o.deletesAt ? `Deleted from ${date(o.deletesAt)} on`
    : o.wouldDeleteAt ? `Would ${o.confirmed ? 'have been' : 'be'} deleted from ${date(o.wouldDeleteAt)} on`
      : deletes ? 'No date yet' : 'Its data stays',
})

const PLAN = { ended: 'Its subscription ended', none: 'No plan' }

/** Whose organization it is that has Free, by its name now, had it or could, how its plan stands and what becomes of its data: { who, plan, data }. */
export const freeSays = (o, name) => ({
  who: canceledSays(o).who,
  plan: PLAN[o.status] ?? (o.status === 'freeEnded' ? `${name} has ended` : o.kept ? `Keeps ${name} for good` : o.endsAt ? `${name} until ${date(o.endsAt)}` : `${name}, no end`),
  data: canceledSays(o).data,
})

/** What of an organization would be deleted, as one sentence. */
export function contentsSay({ workspaces, tasks, files, others }) {
  const all = [[workspaces, 'workspace'], [tasks, 'task'], [files, 'file'], [others, 'other record']].filter(([n]) => n).map(([n, one]) => plural(n, one))
  if (!all.length) return 'Nothing but what add-ons may keep for it.'
  const last = all.pop()
  return `${all.length ? `${all.join(', ')} and ` : ''}${last}, and what add-ons keep for it.`
}

/** When Free ends, as the list says it: the first date, and for how many unless it is for all. '' for no date. */
export function freeEnds({ freeEndsAt, freeEnding, freeEndsForAll }) {
  if (!freeEndsAt) return ''
  return `Ends on ${date(freeEndsAt)}${freeEndsForAll ? '' : ` for ${plural(freeEnding, 'organization')}`}.`
}

const TOLD = 'To change it for them, you have to do it in Stripe, and write to them 30 days before.'

/** Who pays which price once one of `item`, 'seat' or 'agent', is another; '' while none is or nobody pays one. */
export function newPrice(plan, before, item) {
  const n = before.organizations
  if (!n || !PRICES.some((f) => f.startsWith(item) && before[f] && plan[f] !== before[f])) return ''
  // Not who came while no extra agents were sold: they have no old price.
  if (item === 'agent') return 'A new price, also a lower one, is for new customers. Who subscribed at the old price keeps it. ' + TOLD
  return `A new price, also a lower one, is for new customers. ${plural(n, 'organization')} on this plan ${n === 1 ? 'keeps its' : 'keep their'} price. ${TOLD}`
}
