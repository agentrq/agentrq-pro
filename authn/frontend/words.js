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

/** What a yes waits for, by the name the server gives it: controller.ErrFull and ErrSeatsChange. */
export const WAITS = {
  seat: 'The organization has no free seat: ask the person who invited you to add one. Your invitation stays open.',
  change: 'The seats of the organization are being changed: try again in a few minutes.',
}

/** A server's refusal as a sentence: they are written without the capital and the period. */
export const sentence = (said) => `${named(said)}${/[.!?]$/.test(said) ? '' : '.'}`
