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

const UNDONE = 'No clear answer came. The change may have been taken back, or not: look at your plan.'

// The browser's own words for a lost connection say nothing of what is done.
const settle = (path, body, unsure) => ask(path, 'POST', body, unsure).catch((e) => { throw e.status ? e : new Error(unsure) })

// Whether the server refused, which is the one clear answer to something
// that was not done.
export const refused = (e) => e.status >= 400 && e.status < 500 && e.status !== 424

export const fetchBilling = () => ask('', 'GET', null, 'Your plan could not be loaded.')

// The same once the server has asked Stripe: whoever comes back from Stripe's
// page waits for nothing else.
export const refreshBilling = () => ask('/refresh', 'POST', null, 'Your plan could not be loaded.')

// The address of Stripe's page to subscribe on, and of the one to manage the
// subscription: how it is paid, its invoices and cancelling.
// The page to subscribe on is for `order`, with what was shown (orderOf).
export const openCheckout = (order) => ask('/checkout', 'POST', order, FAILED).then((page) => page.url)
export const openPortal = () => ask('/portal', 'POST', null, FAILED).then((page) => page.url)

// What is paid next, { amount, taxed }: in cents without the tax, and whether
// tax comes on top. null for nothing.
export const fetchNextPayment = () => ask('/payment', 'GET', null, FAILED).then((payment) => (payment.amount || payment.taxed || payment.onItsWay || payment.discounted ? payment : null))

// What a change { planId, period, extraAgents } costs, and the change itself at
// that price: { payUrl } is Stripe's page where the payment did not go through.
export const quoteChange = (change) => ask('/quote', 'POST', change, FAILED)
export const makeChange = (change, quote) => settle('/change', { ...change, quote }, UNSURE)

// Has the change that is shown (waitingOf), which is still to come or waits for
// its payment, not be made. Another one by then is left alone.
export const takeBack = (shown) => settle('/change/undo', shown, UNDONE)

// The subscriptions that end with what the person founded, and to have one end
// on the day that was shown instead.
export const fetchFounded = () => ask('/founded', 'GET', null, 'Your subscriptions could not be loaded.')
export const cancelFounded = (organizationId, until) => settle(`/founded/${organizationId}/cancel`, { until },
  'No clear answer came. The subscription may be cancelled, or not: look here again in a few minutes.')
