// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The Stripe add-on's part of the web app: the Billing tab of the account's
// settings, after the organization it is about.
import BillingPanel from './components/BillingPanel.vue'

// A card.
const BILLING_ICON = 'M3 10h18M7 15h2M5 6h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z'

export default {
  name: 'stripe',
  // The server's address of this tab, where Stripe's pages lead back to, is
  // made of the add-on's name and this id (billingPath).
  accountSettingsTabs: [{ id: 'billing', label: 'Billing', icon: BILLING_ICON, after: 'profile', component: BillingPanel }],
}
