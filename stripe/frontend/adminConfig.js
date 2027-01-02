// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `stripe` block of the server's config on the admin pages.
export const adminConfig = {
  help: {
    stripe: "Lets an organization subscribe to a plan through Stripe. It needs the Sign-in add-on on, with a valid AgentRQ Pro license key, and the Stripe account and its key in the server's environment: AGENTRQ_STRIPE_ACCOUNT_ID and AGENTRQ_STRIPE_ACCOUNT_SECRET. Without them it does not run, and nobody needs a plan.",
    'stripe.enabled': 'Turns this add-on on. Takes effect at the next start. Off by default, and always on while AGENTRQ_STRIPE_ENABLED is true.',
    'stripe.allowLiveKey': 'Lets the server use a live key, which charges real money. Off, only the key of a Stripe sandbox is taken.',
    'stripe.managedPayments': 'Stripe is the seller, and takes care of the taxes. Off, you are the seller, and the taxes are yours to see to. A change counts from the next start on, for new subscriptions: those that run keep their seller.',
    'stripe.promotionCodes': 'Let customers enter a promotion code on Stripe’s checkout page. Create codes in Stripe. Off by default. Restart to apply. AGENTRQ_STRIPE_PROMOTION_CODES=true turns it on.',
    'stripe.termsVersion': 'Which terms are at the address in app.termsUrl, such as their date: whoever subscribes has to accept them. With an address and no version nobody can subscribe. Change it whenever they change: whoever subscribes next accepts the new ones. Takes effect at the next start.',
    'stripe.supportEmail': 'Where customers write to cancel with money back, where the law gives them that: private buyers in the United Kingdom are told it by email. Empty, the email names the support of Link, which sells for you, or the server alone. Takes effect at the next start.',
    'stripe.followUp': 'Shows the admins who has no subscription, or a trial that ends or stands still, on the Plans page, and lets them write to one person at a time. Nothing is sent by itself. Off by default. Takes effect at the next start.',
    'stripe.followUpReplyTo': 'Where the answers to these emails go: one email address that somebody reads. Needed to write to anybody. Takes effect at the next start.',
    'stripe.followUpCompany': 'The name of the company that sends these emails, at the end of each. Needed to write to anybody. Takes effect at the next start.',
    'stripe.followUpAddress': 'The postal address of that company, on one line, at the end of each email. Needed to write to anybody. Takes effect at the next start.',
    'stripe.followUpBcc': 'Who gets a copy (BCC) of each of these emails: up to 5 email addresses, with commas between them. The person does not see it, and the admin can change it for each email. Empty for none. Takes effect at the next start.',
    'stripe.followUpAlerts': 'Sends an email to followUpAlertsTo when somebody new is on that list: at most one an hour, several people together. It names the organizations, and no address. Off by default. Takes effect at the next start.',
    'stripe.followUpAlertsTo': 'The one email address that is told of somebody new on that list. Takes effect at the next start.',
  },
}
