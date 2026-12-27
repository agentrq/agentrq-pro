// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// What the organization a person works in has and can buy, through the app's
// apiFetch, so it renews the session and backs off as the app's own calls do.
import { API_BASE_URL, apiFetch } from '../../agentrq/frontend/src/api'

async function ask(path, method, body, fallback) {
  const res = await apiFetch(`${API_BASE_URL}/billing${path}`, {
    method,
    ...(body && { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  })
  if (res.ok) return res.json()
  // A 5xx says only "internal server error", which is worth less than this.
  const said = res.status < 500 && (await res.json().catch(() => null))?.error?.message
  throw Object.assign(new Error(said || fallback), { status: res.status })
}

const FAILED = 'That did not work. Try again.'
const UNSURE = 'No clear answer came. The change may have been made, and paid: look at your plan before you try again.'

// Whether the server refused, which is the one clear answer to a change that
// was not made.
export const refused = (e) => e.status >= 400 && e.status < 500 && e.status !== 424

export const fetchBilling = () => ask('', 'GET', null, 'Your plan could not be loaded.')

// The same once the server has asked Stripe: whoever comes back from Stripe's
// page waits for nothing else.
export const refreshBilling = () => ask('/refresh', 'POST', null, 'Your plan could not be loaded.')

// The address of Stripe's page to subscribe on, and of the one for the card,
// the invoices and cancelling.
// The page to subscribe on is for `order`, with what was shown (orderOf).
export const openCheckout = (order) => ask('/checkout', 'POST', order, FAILED).then((page) => page.url)
export const openPortal = () => ask('/portal', 'POST', null, FAILED).then((page) => page.url)

// What is paid next, with the tax, in cents; 0 for nothing.
export const fetchNextPayment = () => ask('/payment', 'GET', null, FAILED).then((payment) => payment.amount)

// What a change { planId, period, extraAgents } costs, and the change itself at
// that price: { payUrl } is Stripe's page where the payment did not go through.
export const quoteChange = (change) => ask('/quote', 'POST', change, FAILED)
export const makeChange = (change, quote) => ask('/change', 'POST', { ...change, quote }, UNSURE).catch((e) => {
  // The browser's own words for a lost connection say nothing of it.
  throw e.status ? e : new Error(UNSURE)
})

// Has a change that is still to come, or that waits for its payment, not be
// made.
export const takeBack = () => ask('/change', 'DELETE', null, FAILED)
