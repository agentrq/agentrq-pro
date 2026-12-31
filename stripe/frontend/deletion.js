// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The words of the dialog that asks whether to cancel or to delete
// (components/DeletionDialog.vue), of the server's subscriptions: `standing` is
// runs, canceled, late, byHand or elsewhere. That nothing is paid back is said wherever
// there is paid time, with what entity.Refunds says of the law, and never of a
// trial, for which nobody paid.
import { day } from './billing'

const NO_REFUND = 'There is no refund for unused days, except where the law gives you that right.'

const ALONE = {
  runs: (s) => (s.trial ? `If you want, you can go on using the trial until ${day(s.until)}, and pay nothing.`
    : `${NO_REFUND} If you want, you can keep your subscription until ${day(s.until)} and use the time you paid for.`),
  canceled: (s) => (s.trial ? `Your trial is cancelled. Everything works until ${day(s.until)}, and you pay nothing.`
    : `Your subscription is cancelled. Everything works until ${day(s.until)}, and nothing more is charged. ${NO_REFUND}`),
  late: () => 'The last payment of your subscription did not go through, so there is no paid time left to use.',
  byHand: () => `Your subscription was set up in Stripe itself, so it cannot be cancelled here. ${NO_REFUND} To use the time you paid for, ask the people who run this server to cancel it, and delete nothing until then.`,
  elsewhere: () => 'Your subscription is in another Stripe account than the one this server uses now, so deleting does not end it. Before you delete, ask the people who run this server to cancel it there, or you may be charged again.',
}

const EACH = {
  runs: (s) => `${s.trial ? 'trial' : 'paid'} until ${day(s.until)}`,
  canceled: (s) => `cancelled, works until ${day(s.until)}`,
  late: () => 'the last payment did not go through, so there is no paid time left to use',
  byHand: () => 'set up in Stripe itself, so ask the people who run this server to cancel it',
  elsewhere: () => 'in another Stripe account, which deleting does not end: ask the people who run this server to cancel it there first, or you may be charged again',
}

/** What is said first, of one subscription or of all of them. */
export function lead(all) {
  if (all.length === 1) return ALONE[all[0].standing](all[0])
  const runs = all.filter((s) => s.standing === 'runs')
  const paid = all.some((s) => !s.trial && !['late', 'elsewhere'].includes(s.standing))
  const keep = !runs.length ? 'What you delete has these subscriptions:'
    : runs.every((s) => s.trial) ? 'If you want, you can go on using each trial until its date, and pay nothing.'
      : 'If you want, you can keep each subscription until its date and use the time you paid for.'
  return paid ? `${NO_REFUND} ${keep}` : keep
}

/** One of several, after its organization's name. */
export const line = (s) => EACH[s.standing](s)

/** What the button that cancels offers says, of `all` that there are. */
export const cancels = (offers, all) => (offers.length > 1 ? `Cancel the ${offers.length} subscriptions`
  : all > 1 && offers.length ? `Cancel the subscription of ${offers[0].name}` : 'Cancel the subscription')

/** What cancelling them does. */
export function choice(offers) {
  const until = offers.length > 1 ? 'the date of each' : day(offers[0].until)
  const waits = offers.some((s) => s.waits) ? ' A change that you planned is taken back first.' : ''
  return `Nothing is charged any more, and everything works until ${until}. Nothing is deleted now.${waits}`
}

/** What becomes of the data once they are over, as the server is set up. */
export function after(over) {
  const days = Math.max(...over.map((s) => s.dataDays ?? 0))
  return days ? `After that we email you, and your data is deleted ${days} days after that email at the earliest. You can delete it yourself at any time before.`
    : 'After that your data stays until you delete it.'
}

/** How to go on after all; `here` is whether Billing is of the one it is about. */
export function takeBack(canceled, here) {
  const where = here ? 'open Billing' : canceled.length > 1 ? 'open Billing in its organization' : `open Billing in ${canceled[0].name}`
  return `To keep ${canceled.length > 1 ? 'one' : 'it'} after all, ${where} before then and choose Manage subscription.`
}
