// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The Stripe add-on's part of the web app: the admins' Plans page, and the
// Billing tab of the account's settings.
import BillingPanel from './components/BillingPanel.vue'

// A card.
const BILLING_ICON = 'M3 10h18M7 15h2M5 6h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z'

export default {
  name: 'stripe',
  pages: [{ path: '/plan', name: 'no-plan', component: () => import('./views/NoPlanView.vue'), meta: { public: true } }],
  adminPage: {
    label: 'Plans',
    // Two sheets, one on the other.
    icon: 'M8 7V5a2 2 0 0 1 2-2h8a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2h-2M6 7h8a2 2 0 0 1 2 2v10a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V9a2 2 0 0 1 2-2z',
    component: () => import('./views/PlansAdminView.vue'),
  },
  accountSettingsTabs: [{ id: 'billing', label: 'Billing', icon: BILLING_ICON, after: 'profile', component: BillingPanel }],
}
