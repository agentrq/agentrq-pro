// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** An amount in cents as a person reads it: 2000 is $20, 2050 is $20.50. */
export const money = (cents) => (cents / 100).toLocaleString('en-US', { style: 'currency', currency: 'USD', minimumFractionDigits: cents % 100 ? 2 : 0 })

/** What is paid, always with its cents: 2000 is $20.00. */
const exact = (cents) => (cents / 100).toLocaleString('en-US', { style: 'currency', currency: 'USD' })
/** What is paid, and that tax comes on top where it does: "$20.00 + tax". How much that is, Stripe says. */
export const pays = (cents, taxed, each = '') => `${exact(cents)}${each && ` ${each}`}${taxed ? ' + tax' : ''}`

/** One thing or many: plural(1, 'person', 'people') is "1 person". */
export const plural = (n, one, many = `${one}s`) => `${n.toLocaleString('en-US')} ${n === 1 ? one : many}`

/** What a year costs less than twelve months, as "2 months off"; '' for nothing. */
export function yearOff({ seatMonth, seatYear }) {
  const less = seatMonth && seatYear ? seatMonth * 12 - seatYear : 0
  if (less <= 0) return ''
  const months = Math.floor(less / seatMonth)
  return months ? `${plural(months, 'month')} off` : `${money(less)} off`
}

/** What a plan costs for a person in a period; 0 where it is not sold so. */
export const seatPrice = (offer, period) => (period === 'year' ? offer.seatYear : offer.seatMonth)
/** The same for an extra agent. */
export const agentPrice = (offer, period) => (period === 'year' ? offer.agentYear : offer.agentMonth)
