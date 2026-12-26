// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `authz` block of the server's config on the admin pages.
export const adminConfig = {
  titles: { authz: 'Authorization' },
  help: {
    authz: "Checks each request of a signed-in person for a workspace, a machine, a document and the like against the organization it belongs to. Everyone has an organization of their own, so nothing changes for anyone today. It needs the Sign-in add-on on, with a valid AgentRQ Pro license key. Without that it does not run, and nothing is checked beyond the server's own rules.",
    'authz.enabled': 'Turns this add-on on. Takes effect at the next start. Off by default, and always on while AGENTRQ_AUTHZ_ENABLED is true.',
  },
}
