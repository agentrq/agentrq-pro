// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `limits` block of the server's config on the admin pages.
export const adminConfig = {
  help: {
    limits: "Sets how many active agents, machines and other things an organization may have. Everyone has an organization of their own. Nothing is limited until you set a limit. It needs the Sign-in add-on on, with a valid AgentRQ Pro license key. Without that it does not run, and nothing is limited.",
    'limits.enabled': 'Turns this add-on on. Takes effect at the next start. Off by default, and always on while AGENTRQ_LIMITS_ENABLED is true.',
  },
}
