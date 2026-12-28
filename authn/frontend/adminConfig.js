// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `authn` block of the server's config on the admin pages: what each
// setting says, the list of providers, and the callback URLs to copy.
export const adminConfig = {
  titles: { authn: 'Sign-in' },
  // As the login page's buttons.
  order: { authn: ['google', 'github', 'oauth2Providers', 'invitePeople'] },
  help: {
    authn: { help: 'Signs people in with Google, GitHub and other OAuth2 or OpenID Connect providers.', more: 'Any valid AgentRQ Pro license key runs it. It starts with the providers this server had before, and their callback URLs stay the same.' },
    'authn.enabled': { help: 'Back up the database before you first turn this on: that start moves the accounts here. While it is off, only the root access token signs in.', more: 'The same goes while it is on without a valid license key. It is always on while AGENTRQ_AUTHN_ENABLED is true.' },
    'authn.google': 'Sign in with a Google account.',
    'authn.google.clientId': { help: 'The OAuth client ID from the Google Cloud console.', empty: 'None, no button on the login page' },
    'authn.google.clientSecret': 'Belongs to that client ID.',
    'authn.github': 'Sign in with a GitHub account.',
    'authn.github.clientId': { help: 'The client ID of the GitHub OAuth app.', empty: 'None, no button on the login page' },
    'authn.github.clientSecret': 'Belongs to that client ID.',
    'authn.oauth2Providers': { help: 'Other providers, each with a button on the login page.', more: 'Any OAuth2 server whose userinfo endpoint answers with the OpenID Connect claims. A sign-in whose email the provider has not verified is refused.' },
    'authn.oauth2Providers.id': { help: 'Names the provider in its callback URL, such as gitlab.', more: 'Up to 32 lowercase letters, digits or -. Changing it changes the callback URL, and the client secret must be typed again.' },
    'authn.oauth2Providers.name': 'The button reads "Continue with" this name.',
    'authn.oauth2Providers.clientId': 'The client ID the provider issued.',
    'authn.oauth2Providers.clientSecret': 'Belongs to that client ID.',
    'authn.oauth2Providers.authUrl': { url: true, help: "The provider's authorization endpoint.", more: 'HTTPS, or HTTP on localhost.' },
    'authn.oauth2Providers.tokenUrl': { url: true, help: "The provider's token endpoint.", more: 'HTTPS, or HTTP on localhost.' },
    'authn.oauth2Providers.userInfoUrl': { url: true, help: "The provider's userinfo endpoint.", more: 'It must return email and email_verified. HTTPS, or HTTP on localhost.' },
    'authn.oauth2Providers.scopes': 'Comma separated, such as openid, email, profile.',
    'authn.oauth2Providers.iconUrl': { help: 'The icon on the button. With none, a key.', more: 'An uploaded image is cropped square and resized to 40×40. It is kept in S3 when that has an endpoint and bucket, in the storage directory otherwise.' },
    'authn.invitePeople': { help: 'Lets the admins of an organization invite others to work in it.', more: 'They join only if they say yes. Off, nobody is invited and nobody joins. Who is in already stays, and can be removed.' },
  },
  lists: {
    'authn.oauth2Providers': {
      noun: 'provider',
      secrets: ['clientSecret'],
      fields: {
        id: '', name: '', clientId: '', clientSecret: '', authUrl: '', tokenUrl: '', userInfoUrl: '',
        scopes: ['openid', 'email', 'profile'], iconUrl: '',
      },
    },
  },
  callbacks: {
    'authn.google': [{ path: '/api/v1/auth/google/callback', signIn: true, hint: 'Add this as an authorized redirect URI of the OAuth client in the Google Cloud console.' }],
    'authn.github': [{ path: '/api/v1/auth/github/callback', signIn: true, hint: 'Add this as an authorization callback URL of the GitHub OAuth app.' }],
    'authn.oauth2Providers': [{ path: '/api/v1/auth/oauth2/{id}/callback', signIn: true, hint: 'Register this as the redirect (callback) URL of the OAuth app at the provider.' }],
  },
}
