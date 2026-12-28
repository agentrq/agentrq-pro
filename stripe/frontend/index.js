// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The Stripe add-on's part of the web app: the Billing tab of the account's
// settings, after the organization it is about, the same as a page of its own,
// and on the admin pages its settings and the plans.
import { adminConfig } from './adminConfig'
import BillingPanel from './components/BillingPanel.vue'

const BILLING_ICON = 'M3 10h18M7 15h2M5 6h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z'
// Layers, one plan over the other.
const PLANS_ICON = 'M12 4l9 4.5-9 4.5-9-4.5L12 4zM3 12.5L12 17l9-4.5M3 16.5L12 21l9-4.5'

export default {
  name: 'stripe',
  adminConfig,
  adminPage: { label: 'Plans', icon: PLANS_ICON, component: () => import('./views/PlansAdminView.vue') },
  // The server's address of this tab, where Stripe's pages lead back to, is
  // made of the add-on's name and this id (billingPath).
  // The website links to the page: signed out, it is gone back to after the
  // sign-in, with ?period=year or month.
  pages: [{ path: '/billing', component: () => import('./views/BillingView.vue'), meta: { resume: true } }],
  accountSettingsTabs: [{ id: 'billing', label: 'Billing', icon: BILLING_ICON, after: 'profile', component: BillingPanel }],
}
