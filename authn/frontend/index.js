// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The sign-in add-on's part of the web app: its settings on the admin pages,
// the person's organization and its people on their Settings page, after their
// profile, the accounts its profile menu lists, the page behind an invitation,
// the one that creates an organization, the one for somebody in none, and the
// supervisor workspace of an account in an organization.
// The login page draws its buttons itself, from the providers the server says
// it signs people in with.
import { fetchUser } from '../../agentrq/frontend/src/api'
import { adminConfig } from './adminConfig'
import { fetchAccounts, fetchMyInvitations } from './api'
import { supervisorPart } from './supervisor'
import { named } from './words'
import OrganizationPanel from './components/OrganizationPanel.vue'

const ORGANIZATION_ICON = 'M19 21V5a2 2 0 00-2-2H7a2 2 0 00-2 2v16m14 0h2m-2 0h-5m-9 0H3m2 0h5M9 7h1m-1 4h1m4-4h1m-1 4h1m-5 10v-5a1 1 0 011-1h2a1 1 0 011 1v5m-4 0h4'

// The profile menu's: whom this person can work for, and as what, then the
// invitations waiting for their answer, which a server without them lacks. Last,
// for who has no organization of their own, the page that creates one.
async function accounts() {
  const [mine, invitations, me] = await Promise.all([fetchAccounts(), fetchMyInvitations().catch(() => []), fetchUser().catch(() => null)])
  return [
    ...mine.map((a) => ({ id: a.accountId, name: a.name, note: named(a.role) })),
    ...invitations.map((i) => ({ id: `invitation-${i.id}`, name: i.organizationName, note: 'Invited', to: '/organization-invitation?list=1' })),
    ...(me && !mine.some((a) => a.accountId === me.id) ? [{ id: 'new-organization', name: 'Create organization', to: '/new-organization' }] : []),
  ]
}

export default {
  name: 'authn',
  adminConfig,
  accounts,
  shell: supervisorPart,
  pages: [{ path: '/organization-invitation', name: 'authn-invitation', component: () => import('./components/InvitationPage.vue'), meta: { public: true } },
    // Where the profile menu leads who has no organization of their own.
    { path: '/new-organization', name: 'authn-new-organization', component: () => import('./components/NewOrganizationPage.vue'), meta: { public: true } },
    // Where the app sends somebody who is in no organization.
    { path: '/no-organization', name: 'authn-no-organization', component: () => import('./components/NoOrganizationPage.vue'), meta: { public: true } }],
  accountSettingsTabs: [{ id: 'organization', label: 'Organization', icon: ORGANIZATION_ICON, after: 'profile', component: OrganizationPanel }],
}
