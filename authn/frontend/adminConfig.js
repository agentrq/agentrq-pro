// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `authn` block of the server's config on the admin pages. Its providers
// are edited as the server's own are: the same list, callback URLs and help.
export const adminConfig = {
  like: {
    'authn.google': 'auth.google',
    'authn.github': 'auth.github',
    'authn.oauth2Providers': 'auth.oauth2Providers',
  },
  help: {
    authn: 'Signs people in with Google, GitHub and other OAuth2 or OpenID Connect providers. It starts with the providers set under Auth, and their callback URLs stay the same. Any valid AgentRQ Pro license key runs it. Without one, only the root access token can sign in while this is on. Turned off, the providers under Auth sign people in again if the server still has them, so remove a provider, or replace its secret, in both places.',
    'authn.enabled': 'Turns this add-on on: it signs people in, with the providers below. Takes effect at the next start. Off by default, and always on while AGENTRQ_AUTHN_ENABLED is true.',
  },
}
