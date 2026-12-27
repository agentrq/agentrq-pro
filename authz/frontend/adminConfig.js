// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `authz` block of the server's config on the admin pages.
export const adminConfig = {
  titles: { authz: 'Authorization' },
  help: {
    authz: { help: 'Checks each request of a signed-in person against the organization the object belongs to.', more: 'Such as a workspace, a machine or a document. Everyone has an organization of their own, so nothing changes for anyone today.' },
    'authz.enabled': { help: 'It needs the Sign-in add-on on, with a valid AgentRQ Pro license key.', more: "Without that it does not run, and nothing is checked beyond the server's own rules. It is always on while AGENTRQ_AUTHZ_ENABLED is true." },
  },
}
