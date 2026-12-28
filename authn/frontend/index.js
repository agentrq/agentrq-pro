// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The sign-in add-on's part of the web app: its settings on the admin pages,
// the person's organization on their Settings page, after their profile, and
// the move off an organization of theirs that they deleted.
// The login page draws its buttons itself, from the providers the server says
// it signs people in with.
import { adminConfig } from './adminConfig'
import LeaveDeleted from './components/LeaveDeleted.vue'
import OrganizationPanel from './components/OrganizationPanel.vue'

const ORGANIZATION_ICON = 'M19 21V5a2 2 0 00-2-2H7a2 2 0 00-2 2v16m14 0h2m-2 0h-5m-9 0H3m2 0h5M9 7h1m-1 4h1m4-4h1m-1 4h1m-5 10v-5a1 1 0 011-1h2a1 1 0 011 1v5m-4 0h4'

export default {
  name: 'authn',
  adminConfig,
  shell: { switcher: LeaveDeleted },
  accountSettingsTabs: [{ id: 'organization', label: 'Organization', icon: ORGANIZATION_ICON, after: 'profile', component: OrganizationPanel }],
}
