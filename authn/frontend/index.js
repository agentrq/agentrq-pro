// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The sign-in add-on's part of the web app: its settings on the admin pages,
// the person's organization and its people on their Settings page, after their
// profile, the accounts its profile menu lists, the page behind an invitation,
// the one that creates an organization, the one for somebody in none, and the
// supervisor workspace of an account in an organization.
// A workspace's settings have where to move it, for who is in several.
// The login page draws its buttons itself, from the providers the server says
// it signs people in with.
import { personEpoch } from '../../agentrq/frontend/src/utils/personState'
import { adminConfig } from './adminConfig'
import { fetchMyInvitations, fetchWorkplaces } from './api'
import { places } from './places'
import { supervisorPart } from './supervisor'
import { named } from './words'
import OrganizationPanel from './components/OrganizationPanel.vue'
import WorkspaceOrganizationTab from './components/WorkspaceOrganizationTab.vue'

const ORGANIZATION_ICON = 'M19 21V5a2 2 0 00-2-2H7a2 2 0 00-2 2v16m14 0h2m-2 0h-5m-9 0H3m2 0h5M9 7h1m-1 4h1m4-4h1m-1 4h1m-5 10v-5a1 1 0 011-1h2a1 1 0 011 1v5m-4 0h4'

// The profile menu's: whom this person can work for, and as what, then the
// invitations waiting for their answer, which a server without them lacks. Last,
// for who may make an organization, the page that does.
let reads = 0
async function accounts() {
  const read = ++reads
  const epoch = personEpoch()
  const [{ accounts: mine, canCreate }, invitations] = await Promise.all([fetchWorkplaces(), fetchMyInvitations().catch(() => [])])
  // Not the last person's, answered late, nor an older list over a newer one.
  if (read === reads && epoch === personEpoch()) places.value = mine
  return [
    ...mine.map((a) => ({ id: a.accountId, name: a.name, note: named(a.role) })),
    ...invitations.map((i) => ({ id: `invitation-${i.id}`, name: i.organizationName, note: 'Invited', to: '/organization-invitation?list=1' })),
    ...(canCreate ? [{ id: 'new-organization', name: 'Create organization', to: '/new-organization' }] : []),
  ]
}

export default {
  name: 'authn',
  adminConfig,
  accounts,
  shell: supervisorPart,
  pages: [{ path: '/organization-invitation', name: 'authn-invitation', component: () => import('./components/InvitationPage.vue'), meta: { public: true } },
    // Where the profile menu leads who makes an organization.
    { path: '/new-organization', name: 'authn-new-organization', component: () => import('./components/NewOrganizationPage.vue'), meta: { public: true } },
    // Where the app sends somebody who is in no organization.
    { path: '/no-organization', name: 'authn-no-organization', component: () => import('./components/NoOrganizationPage.vue'), meta: { public: true } }],
  accountSettingsTabs: [{ id: 'organization', label: 'Organization', icon: ORGANIZATION_ICON, after: 'profile', component: OrganizationPanel }],
  // Read as it is drawn: the organizations are known only once the menu has them.
  get workspaceSettingsTabs() {
    return places.value.length > 1 ? [{ id: 'organization', label: 'Organization', icon: ORGANIZATION_ICON, component: WorkspaceOrganizationTab }] : []
  },
}
