// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The sign-in add-on's part of the web app: its settings on the admin pages.
// The login page draws its buttons itself, from the providers the server says
// it signs people in with.
import { adminConfig } from './adminConfig'

export default { name: 'authn', adminConfig }
