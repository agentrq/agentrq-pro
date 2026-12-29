// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { loginErrorMessage } from '../../../agentrq/frontend/src/utils/loginRedirect.js'
import addOn from '../index.js'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import { supervisorPart } from '../supervisor'

describe('the sign-in add-on', () => {
  it('registers under the name the server knows it by', () => {
    expect(addOn.name).toBe('authn')
  })

  it('adds the supervisor workspace of an account in an organization to the shell', () => {
    expect(addOn.shell).toBe(supervisorPart)
  })

  it('says what the block, its switch and each provider setting do', () => {
    const fields = addOn.adminConfig.lists['authn.oauth2Providers'].fields
    expect(Object.keys(addOn.adminConfig.help)).toEqual([
      'authn', 'authn.enabled',
      'authn.google', 'authn.google.clientId', 'authn.google.clientSecret',
      'authn.github', 'authn.github.clientId', 'authn.github.clientSecret',
      'authn.oauth2Providers', ...Object.keys(fields).map((k) => `authn.oauth2Providers.${k}`),
      'authn.invitePeople',
    ])
  })

  it('says of Google and GitHub alike what no client ID means', () => {
    const { help } = addOn.adminConfig
    expect(help['authn.google.clientId'].empty).toBe('None, no button on the login page')
    expect(help['authn.github.clientId'].empty).toBe(help['authn.google.clientId'].empty)
  })

  it('is called by its name on the config page, its providers in the order of the login page', () => {
    expect(addOn.adminConfig.titles).toEqual({ authn: 'Sign-in' })
    expect(addOn.adminConfig.order).toEqual({ authn: ['google', 'github', 'oauth2Providers', 'invitePeople'] })
  })

  it('edits the other providers as a list, their secret hidden', () => {
    const list = addOn.adminConfig.lists['authn.oauth2Providers']
    expect(list.noun).toBe('provider')
    expect(list.secrets).toEqual(['clientSecret'])
    // The server keeps an entry's secret by its id.
    expect(Object.keys(list.fields)).toEqual(['id', 'name', 'clientId', 'clientSecret', 'authUrl', 'tokenUrl', 'userInfoUrl', 'scopes', 'iconUrl'])
  })

  it('gives each provider its callback URL, at every address a sign-in finishes at', () => {
    const handler = readFileSync(resolve(__dirname, '../../internal/handler/handler.go'), 'utf-8')
    expect(Object.entries(addOn.adminConfig.callbacks).map(([path, [c]]) => [path, c.path, c.signIn])).toEqual([
      ['authn.google', '/api/v1/auth/google/callback', true],
      ['authn.github', '/api/v1/auth/github/callback', true],
      ['authn.oauth2Providers', '/api/v1/auth/oauth2/{id}/callback', true],
    ])
    // The routes the add-on serves.
    for (const route of ['/google/callback', '/github/callback', '/callback']) expect(handler).toContain(route)
  })

  it('warns before the first start, and says who can sign in without a license and once it is off', () => {
    const { help, more } = addOn.adminConfig.help['authn.enabled']
    // In sight, not behind More.
    expect(help).toContain('Back up the database')
    expect(help).toContain('While it is off, only the root access token signs in.')
    expect(more).toContain('The same goes while it is on without a valid license key.')
    expect(more).toContain('AGENTRQ_AUTHN_ENABLED')
  })

  // The login page shows nothing for a code it does not know. noAccountInRegion
  // is not one of these: the page answers it with links.
  it.each(['signInExpired', 'signInFailed', 'licenseUserLimit', 'googleEmailUnverified', 'githubEmailUnverified', 'oauth2EmailUnverified'])('sends %s, which the login page explains', (code) => {
    expect(readFileSync(resolve(__dirname, '../../internal/handler/handler.go'), 'utf-8')).toContain(code.replace(/^(google|github|oauth2)/, ''))
    expect(loginErrorMessage(code)).not.toBe('')
  })
})

describe('the accounts in the profile menu', () => {
  afterEach(() => vi.unstubAllGlobals())

  const listed = async (accounts, invitations = [], userStatus = 200) => {
    forgetUser()
    vi.stubGlobal('fetch', vi.fn(async (url) => {
      const body = url.endsWith('/auth/user') ? { id: '8', accountId: '7' }
        : url.endsWith('/organizations') ? { accounts } : { invitations }
      const status = url.endsWith('/auth/user') ? userStatus : 200
      return { ok: status === 200, status, headers: new Headers(), json: async () => body }
    }))
    return (await addOn.accounts()).map((a) => [a.name, a.to])
  }
  const fay = { accountId: '7', name: 'Fay', role: 'member' }
  const own = { accountId: '8', name: 'Personal', role: 'admin' }

  it('offers to create an organization to who has none of their own listed, last', async () => {
    expect(await listed([fay], [{ id: '30', organizationName: 'Engine Works' }])).toEqual([
      ['Fay', undefined], ['Engine Works', '/organization-invitation?list=1'], ['Create organization', '/new-organization'],
    ])
    const page = addOn.pages.find((p) => p.path === '/new-organization')
    expect(page.meta.public).toBe(true)
    expect((await page.component()).default).toBeTruthy()
  })

  it('lists the accounts without the offer when it cannot read who is signed in', async () => {
    expect(await listed([fay], [], 500)).toEqual([['Fay', undefined]])
  })

  it('does not to who has one', async () => {
    expect(await listed([own, fay])).toEqual([['Personal', undefined], ['Fay', undefined]])
  })
})
