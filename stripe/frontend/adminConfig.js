// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `stripe` block of the server's config on the admin pages.
export const adminConfig = {
  help: {
    stripe: "Lets an organization subscribe to a plan through Stripe. It needs the Sign-in add-on on, with a valid AgentRQ Pro license key, and the Stripe account and its key in the server's environment: AGENTRQ_STRIPE_ACCOUNT_ID and AGENTRQ_STRIPE_ACCOUNT_SECRET. Without them it does not run, and nobody needs a plan.",
    'stripe.enabled': 'Turns this add-on on. Takes effect at the next start. Off by default, and always on while AGENTRQ_STRIPE_ENABLED is true.',
    'stripe.allowLiveKey': 'Lets the server use a live key, which charges real money. Off, only the key of a Stripe sandbox is taken.',
    'stripe.managedPayments': 'Stripe is the seller, and takes care of the taxes. Off, you are the seller, the taxes are yours to see to, and only cards are taken. A change counts from the next start on, for new subscriptions: those that run keep their seller.',
  },
}
