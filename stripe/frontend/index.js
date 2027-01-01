// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The Stripe add-on's part of the web app: the Billing tab of the account's
// settings, after the organization it is about, the same as a page of its own,
// and on the admin pages its settings and the plans. A member who is no admin
// has neither (member.js).
import { adminConfig } from './adminConfig'
import BillingPanel from './components/BillingPanel.vue'
import DeletionDialog from './components/DeletionDialog.vue'
import SignUpNote from './components/SignUpNote.vue'
import TeamEmailSwitch from './components/TeamEmailSwitch.vue'
import { forgetMember, isFounder, isMember, memberLanding } from './member'

const BILLING_ICON = 'M3 10h18M7 15h2M5 6h14a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2z'
// Layers, one plan over the other.
const PLANS_ICON = 'M12 4l9 4.5-9 4.5-9-4.5L12 4zM3 12.5L12 17l9-4.5M3 16.5L12 21l9-4.5'

// Said of the organization that is deleted, by itself or with its founder's
// account: the Terms' section on deleting an organization, in short.
const ENDS = 'A subscription of your deleted organization ends today, without a refund for unused days, except where the law gives you that right.'

export default {
  name: 'stripe',
  // The records and consents of a subscription, for the controller's
  // recordYears after it ended: a test there holds this to it. Stripe's
  // invoices are Stripe's own, and nothing here erases them. Before it, what a
  // founder loses: read when a dialog's page is opened, after the guard. The
  // page for people in no organization has no guard and says only the records.
  get keptAtDeletion() {
    const records = 'Billing records and what you agreed to before buying are kept for 7 years, without your name or email address. Stripe keeps the invoices, which have both.'
    return isFounder() ? `${ENDS} ${records}` : records
  },
  // In the place of the dialog that confirms the deletion of an account or an
  // organization, where a subscription can be cancelled instead.
  deletionDialog: DeletionDialog,
  // Said before somebody creates an organization of their own. "If", as none
  // is needed while no plan is on sale.
  newOrganizationNote: 'If it needs a plan before anything can run in it, choosing one comes next.',
  // Both ask the server whether there are any emails to speak of.
  notificationSettings: TeamEmailSwitch,
  signUpNote: SignUpNote,
  adminConfig,
  adminPage: { label: 'Plans', icon: PLANS_ICON, component: () => import('./views/PlansAdminView.vue') },
  // The server's address of this tab, where Stripe's pages lead back to, is
  // made of the add-on's name and this id (billingPath).
  // The website links to the page: signed out, it is gone back to after the
  // sign-in, with ?period=year or month.
  pages: [{ path: '/billing', component: () => import('./views/BillingView.vue'), meta: { resume: true } },
    // Where a member of an organization without a plan is sent in its place.
    { path: '/no-plan', component: () => import('./views/NoPlanView.vue') }],
  shell: { landing: memberLanding, forgetPerson: forgetMember },
  // Read when the settings are opened, after the guard.
  get accountSettingsTabs() {
    return isMember() ? [] : [{ id: 'billing', label: 'Billing', icon: BILLING_ICON, after: 'profile', component: BillingPanel }]
  },
}
