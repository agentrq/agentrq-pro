// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The limits add-on's part of the web app: its settings and its page, both on
// the admin pages.
import { adminConfig } from './adminConfig'

export default {
  name: 'limits',
  adminConfig,
  adminPage: {
    label: 'Limits',
    // A gauge.
    icon: 'M4.5 18a9 9 0 1 1 15 0M12 13.5l3.75-4.5M12 13.5h.01',
    component: () => import('./views/LimitsAdminView.vue'),
  },
}
