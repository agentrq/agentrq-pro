// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `authn` block of the server's config on the admin pages: what each
// setting says, the list of providers, and the callback URLs to copy.
export const adminConfig = {
  titles: { authn: 'Sign-in' },
  // As the login page's buttons.
  order: { authn: ['google', 'github', 'oauth2Providers'] },
  help: {
    authn: 'Signs people in with Google, GitHub and other OAuth2 or OpenID Connect providers. It starts with the providers this server had before, and their callback URLs stay the same. Any valid AgentRQ Pro license key runs it. Without one, only the root access token can sign in while this is on. The first start with this on moves the accounts here, so back up the database first. While this is off, only the root access token signs in.',
    'authn.enabled': 'Turns this add-on on: it signs people in, with the providers below. Takes effect at the next start. Off by default, and always on while AGENTRQ_AUTHN_ENABLED is true.',
    'authn.google': 'Sign in with a Google account.',
    'authn.google.clientId': 'The OAuth client ID from the Google Cloud console.',
    'authn.google.clientSecret': 'The OAuth client secret for that client ID.',
    'authn.github': 'Sign in with a GitHub account. The button shows on the login page once a client ID is set.',
    'authn.github.clientId': 'The client ID of the GitHub OAuth app.',
    'authn.github.clientSecret': 'The client secret of the GitHub OAuth app.',
    'authn.oauth2Providers': 'Other sign-in providers: any OAuth2 server whose userinfo endpoint answers with the OpenID Connect claims. Each shows a button on the login page, and its callback URLs to register with the provider. A sign-in whose email the provider has not verified is refused.',
    'authn.oauth2Providers.id': 'Names the provider in its sign-in and callback URLs: lowercase letters, digits and -, such as gitlab. Changing it changes the callback URL, and the client secret must be typed again.',
    'authn.oauth2Providers.name': 'Shown on the button, as Continue with <name>.',
    'authn.oauth2Providers.clientId': 'The client ID the provider issued.',
    'authn.oauth2Providers.clientSecret': 'The client secret the provider issued for that client ID.',
    'authn.oauth2Providers.authUrl': "The provider's authorization endpoint. HTTPS, or HTTP on localhost.",
    'authn.oauth2Providers.tokenUrl': "The provider's token endpoint. HTTPS, or HTTP on localhost.",
    'authn.oauth2Providers.userInfoUrl': "The provider's userinfo endpoint, which must return email and email_verified. HTTPS, or HTTP on localhost.",
    'authn.oauth2Providers.scopes': 'The scopes asked for, comma separated, such as openid, email, profile.',
    'authn.oauth2Providers.iconUrl': 'The icon on the button. An uploaded image is cropped square and resized to 40×40, and kept in S3 when it has an endpoint and bucket, in the storage directory otherwise. Empty shows a key.',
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
