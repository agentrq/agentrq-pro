// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `limits` block of the server's config on the admin pages.
export const adminConfig = {
  help: {
    limits: { help: 'Sets how many active agent connections, machines and other things each user may have.', more: 'Nothing is limited until you set a limit, on the Limits page.' },
    'limits.enabled': { help: 'It needs the Sign-in add-on on, with a valid AgentRQ Pro license key.', more: 'Without that it does not run, and nothing is limited. It is always on while AGENTRQ_LIMITS_ENABLED is true.' },
  },
}
