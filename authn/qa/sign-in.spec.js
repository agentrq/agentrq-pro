// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { createServer } from 'node:http'
import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { clientAddress, openSidebar } from '../../agentrq/qa/lib/app.js'
import { goodKey } from '../../agentrq/qa/lib/license.js'
import { close, listen, newServer } from '../../qa/server.js'

// People sign in with a provider, on the real sign-in add-on. The run's shared
// server has AgentRQ's stand-in for one, and the first start with this one on
// moves the accounts the other checks write: so these run a server of their
// own, which serves the web app built into it.

const SECRET = 'qa-client-secret'
const API = '/api/v1'

// A provider whose sign-in page sends straight back, as Ada. down, it drops
// the server's calls, as one that is unreachable does.
async function startProvider() {
  const provider = { verified: true, down: false }
  const server = createServer((req, res) => {
    const url = new URL(req.url, provider.url)
    const json = (body) => res.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify(body))
    if (url.pathname === '/authorize') {
      const back = new URL(url.searchParams.get('redirect_uri'))
      back.search = new URLSearchParams({ code: 'c1', state: url.searchParams.get('state') })
      return res.writeHead(302, { Location: String(back) }).end()
    }
    if (provider.down) return req.socket.destroy()
    if (url.pathname === '/token') return json({ access_token: 'qa-token', token_type: 'Bearer' })
    if (url.pathname === '/userinfo') return json({ sub: 'ada', name: 'Ada', email: 'ada@example.com', email_verified: provider.verified })
    res.writeHead(404).end()
  })
  provider.url = `http://localhost:${await listen(server)}`
  provider.close = () => close(server)
  return provider
}

let provider, server

// Signs the browser in to the admin pages.
async function admin(context) {
  const res = await context.request.post(`${server.url}/auth/admin/login`, { headers: { 'X-Real-IP': clientAddress() }, data: { rootToken: server.rootToken } })
  expect(res.status(), await res.text()).toBe(200)
}

async function block(context, key) {
  const { configurations } = await (await context.request.get(`${server.url}/admin/v1/configurations`)).json()
  return configurations.find((c) => c.key === key)
}

// Saves a block as the admin page does, for the next start.
async function save(context, key, change) {
  const { value, revision } = await block(context, key)
  const res = await context.request.put(`${server.url}/admin/v1/configurations/${key}`, { data: { value: { ...value, ...change }, reason: 'QA', revision } })
  expect(res.status(), await res.text()).toBe(200)
}

const me = async (context) => {
  const res = await context.request.get(`${server.url}${API}/auth/user`)
  return res.ok() ? (await res.json()).email : res.status()
}

const button = (page, name = 'Acme') => page.getByRole('link', { name: `Continue with ${name}` })

async function signedIn(page) {
  await expect.poll(() => me(page.context())).toBe('ada@example.com')
  await expect(page).not.toHaveURL(/\/login/)
}

async function signIn(page) {
  await page.goto(`${server.url}/login`)
  await button(page).click()
  await signedIn(page)
}

test.describe('sign-in', () => {
  test.beforeAll(async ({ browser }) => {
    provider = await startProvider()
    server = await newServer()
    await server.start()
    const context = await browser.newContext()
    await admin(context)
    await save(context, 'authn', {
      oauth2Providers: [{
        id: 'acme', name: 'Acme', clientId: 'qa-client', clientSecret: SECRET, scopes: ['openid', 'email', 'profile'], iconUrl: '',
        authUrl: `${provider.url}/authorize`, tokenUrl: `${provider.url}/token`, userInfoUrl: `${provider.url}/userinfo`,
      }],
    })
    await context.close()
    await server.start()
  })
  test.afterAll(async () => {
    await server?.end()
    await provider?.close()
  })
  test.beforeEach(() => Object.assign(provider, { verified: true, down: false }))

  test('a person signs in with a provider, and out', async ({ context }) => {
    const page = await context.newPage()
    await signIn(page)

    await openSidebar(page)
    await page.getByRole('button', { name: 'Ada' }).click()
    await page.getByRole('menuitem', { name: 'Log out' }).click()
    await expect(page).toHaveURL(/\/login/)
    await expect(button(page)).toBeVisible()
    expect(await me(context), 'the session after signing out').toBe(401)
  })

  test('a person the provider has not verified is refused, and told what to do', async ({ context }) => {
    provider.verified = false
    const page = await context.newPage()
    await page.goto(`${server.url}/login`)
    await button(page).click()
    await expect(page.getByRole('alert')).toHaveText('Verify your email address with the sign-in provider, then sign in again.')
    expect(await me(context)).toBe(401)
  })

  test('a workspace moves to another organization, which only who is in two is offered', async ({ context }) => {
    const headers = { 'X-Requested-With': 'fetch' }
    const page = await context.newPage()
    await signIn(page)
    const post = async (path, data) => {
      const res = await context.request.post(`${server.url}${API}${path}`, { headers, data })
      expect(res.ok(), await res.text()).toBe(true)
      return res.json()
    }
    const { workspace } = await post('/workspaces', { workspace: { name: 'Loom', description: 'Weaves' } })
    await post(`/workspaces/${workspace.id}/tasks`, { task: { title: 'Weave a scarf', body: 'In blue', createdBy: 'human', assignee: 'human' } })
    const settings = `${server.url}/workspaces/${workspace.id}/settings`
    const tab = page.getByRole('link', { name: 'Organization', exact: true }).or(page.getByRole('button', { name: 'Organization', exact: true })).or(page.getByRole('tab', { name: 'Organization', exact: true }))
    await page.goto(settings)
    await expect(page.getByText('Danger Zone').first()).toBeVisible()
    await expect(tab, 'in one organization').toHaveCount(0)

    await admin(context)
    await save(context, 'authn', { invitePeople: true })
    await server.start()
    await post('/organization', { name: 'Weavers' })
    await page.goto(settings)
    await tab.click()
    await page.getByLabel('Move to another organization').selectOption('Weavers')
    await page.getByTestId('move-workspace').click()
    await expect(page.getByTestId('move-target')).toHaveText('Weavers')
    await page.getByRole('dialog').getByRole('button', { name: 'Move workspace' }).click()

    await expect(page).toHaveURL(new RegExp(`/workspaces/${workspace.id}\\?moved=${workspace.id}$`))
    await expect(page.getByText('Weave a scarf').first()).toBeVisible()
    await page.goto(`${server.url}/settings?tab=addon-authn-organization`)
    await expect(page.getByTestId('organization-name'), 'the page is in the other organization now').toHaveValue('Weavers')
  })

  test('everything a person has moves to another organization, by the keyboard and on a phone', async ({ context }) => {
    const headers = { 'X-Requested-With': 'fetch' }
    const page = await context.newPage()
    await page.setViewportSize({ width: 390, height: 844 })
    await page.emulateMedia({ colorScheme: 'dark' })
    await admin(context)
    await save(context, 'authn', { invitePeople: true })
    await server.start()
    await signIn(page)
    // As a page of that account asks; '' is one's own. A person makes only so
    // many workspaces at once.
    const post = async (path, data, account = '') => {
      let res
      await expect.poll(async () => {
        res = await context.request.post(`${server.url}${API}${path}`, { headers: { ...headers, 'X-Real-IP': clientAddress(), ...(account && { 'X-AgentRQ-Page-Account': account }) }, data })
        return res.status()
      }).not.toBe(429)
      expect(res.ok(), await res.text()).toBe(true)
      return res.json()
    }
    const { workspace } = await post('/workspaces', { workspace: { name: 'Yarn', description: 'Spins', allowAllCommands: true } })
    await post(`/workspaces/${workspace.id}/tasks`, { task: { title: 'Spin some wool', body: 'In green', createdBy: 'human', assignee: 'human' } })
    await post('/machines/enroll', { code: (await post('/machines/codes', {})).code, name: 'build-box' })
    const made = await post('/organization', { name: 'Spinners' })
    // One of the same name is there, and its agent runs no command unasked.
    const there = async (path, data) => {
      await post('/auth/refresh/account', { accountId: made.accountId })
      const answer = await post(path, data, made.accountId)
      await post('/auth/refresh/account', { accountId: '' }, made.accountId)
      return answer
    }
    const { workspace: theirs } = await there('/workspaces', { workspace: { name: 'Yarn', description: 'Winds' } })
    await there(`/workspaces/${theirs.id}/tasks`, { task: { title: 'Wind a ball', body: 'Tight', createdBy: 'human', assignee: 'human' } })
    await post('/workspaces', { workspace: { name: 'Dye', description: 'Colors' } })

    await page.goto(`${server.url}/settings?tab=addon-authn-organization`)
    const where = page.getByLabel('Organization to move everything to')
    await where.focus()
    await page.keyboard.type('Spinners')
    await expect(where.locator('option:checked')).toHaveText('Spinners')
    await page.keyboard.press('Tab')
    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Move everything?' })
    await expect(dialog.getByTestId('move-everything-goes')).toContainText('move to Spinners')
    await expect(dialog.getByTestId('move-everything-machines')).toContainText('build-box')
    const merges = dialog.getByTestId('move-everything-merge')
    await expect(merges.filter({ hasText: 'Yarn' })).toContainText('runs every command without asking')
    await expect(merges.filter({ hasText: 'Dye' })).toHaveCount(0)
    const narrow = async () => expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), 'nothing is wider than the phone').toBe(0)
    await narrow()
    await expect(dialog.getByRole('button', { name: 'Move everything' })).toBeDisabled()
    const agree = async () => {
      await dialog.getByTestId('confirm-text').focus()
      await page.keyboard.type('Spinners')
      await page.keyboard.press('Tab')
      await page.keyboard.press('Tab')
      await page.keyboard.press('Enter')
    }
    // Another of the same name comes up before they say yes: they are asked
    // again, and nothing has moved.
    await there('/workspaces', { workspace: { name: 'Dye', description: 'Green' } })
    await agree()
    await expect(dialog.getByTestId('move-everything-changed')).toContainText('Nothing was moved')
    await expect(merges.filter({ hasText: 'Dye' })).toHaveCount(1)
    await narrow()
    await agree()

    await expect(page.getByTestId('organization-arrived')).toContainText('Everything you had is in this organization now.')
    await expect(page.getByTestId('organization-merged')).toContainText('Yarn')
    await expect(page.getByTestId('organization-name')).toHaveValue('Spinners')
    await page.getByTestId('organization-arrived-machines').click()
    await expect(page.getByText('build-box').first()).toBeVisible()
    await page.goto(`${server.url}/workspaces/${workspace.id}`)
    await expect(page.getByText('Spin some wool').first()).toBeVisible()
    await expect(page.getByText('Wind a ball').first(), 'the task of the one that was there').toBeVisible()
  })

  test('a provider that is down signs nobody in, and does again once it is back', async ({ context }) => {
    provider.down = true
    const page = await context.newPage()
    await page.goto(`${server.url}/login`)
    await button(page).click()
    await expect(page.getByRole('alert')).toHaveText('Sign-in failed. Try again.')
    expect(await me(context)).toBe(401)

    provider.down = false
    await button(page).click()
    await signedIn(page)
  })

  test('an admin edits a provider, sees its callback URL and never its secret', async ({ context }) => {
    await admin(context)
    const page = await context.newPage()
    const open = async () => {
      await page.goto(`${server.url}/admin/config`)
      await page.locator('#config-tab-authn').click()
      await page.getByTestId('settings-entry-toggle').filter({ hasText: 'acme' }).click()
    }
    const field = (name) => page.getByTestId(`config-authn.oauth2Providers.0.${name}`)
    const saveAs = async (reason) => {
      await page.getByTestId('config-reason').fill(reason)
      await page.getByTestId('config-save').click()
    }
    await open()
    await expect(page.getByTestId('panel-help')).toContainText('Signs people in with Google, GitHub')
    await page.getByRole('button', { name: 'More about Enabled' }).click()
    await expect(page.getByTestId('setting-help').first()).toContainText('only the root access token signs in.')
    await expect(page.getByTestId('config-authn.enabled'), 'held on by the variable').toBeDisabled()
    await expect.poll(async () => (await page.getByTestId('config-callback-url').locator('code').allTextContents()).sort()).toEqual(
      ['github', 'google', 'oauth2/acme'].map((id) => `${server.url}${API}/auth/${id}/callback`))
    await expect(field('clientSecret')).toHaveValue('')
    await expect(field('clientSecret')).toHaveAttribute('placeholder', 'Set. Type a new value to replace it')
    expect(JSON.stringify(await block(context, 'authn'))).not.toContain(SECRET)

    // One nobody could sign in with is refused, naming the setting.
    await field('tokenUrl').fill('http://acme.example/token')
    await saveAs('A wrong address')
    await expect(page.getByTestId('field-error')).toContainText('must be an https URL')
    await expect(page.getByTestId('wrong-fields')).toContainText('Token URL')

    await field('tokenUrl').fill(`${provider.url}/token`)
    await field('name').fill('Acme SSO')
    await saveAs('Its new name')
    await expect.poll(async () => (await block(context, 'authn')).value.oauth2Providers[0].name).toBe('Acme SSO')
    await open()
    await expect(field('name')).toHaveValue('Acme SSO')

    // The secret, never typed again, is kept: people still sign in.
    await server.start()
    await page.goto(`${server.url}/login`)
    await button(page, 'Acme SSO').click()
    await signedIn(page)
    await save(context, 'authn', { oauth2Providers: [{ ...(await block(context, 'authn')).value.oauth2Providers[0], name: 'Acme' }] })
    await server.start()
  })

  test('without a license only root signs in, and everyone is back with one', async ({ context, browser }) => {
    const page = await context.newPage()
    await signIn(page)
    const operator = await browser.newContext()
    await admin(operator)
    try {
      await save(operator, 'license', { edition: 'agplv3', key: '' })
      expect(await me(context), 'until the server restarts').toBe('ada@example.com')

      await server.start()
      expect(await me(context), 'signed in, but not let in').toBe(503)
      await page.goto(`${server.url}/login`)
      await expect(page.getByTestId('sign-in-off')).toContainText("Only root can sign in right now: the add-on that signs people in is on, but it isn't running.")
      await expect(button(page)).toHaveCount(0)

      const root = await operator.newPage()
      await root.goto(`${server.url}/admin/config`)
      await root.locator('#config-tab-authn').click()
      await expect(root.getByTestId('config-addon-off')).toContainText('no license key')
      await root.goto(`${server.url}/login`)
      await root.getByPlaceholder('Paste access token...').fill(server.rootToken)
      await root.getByRole('button', { name: 'Access Pipeline' }).click()
      await expect.poll(() => me(operator)).toBe('root@agentrq.local')
    } finally {
      await save(operator, 'license', { edition: 'commercial', key: goodKey })
      await server.start()
      await operator.close()
    }
    expect(await me(context), 'the same session, with a license again').toBe('ada@example.com')
  })

  test('turned off, only root signs in, and the login page says so', async ({ context }) => {
    const page = await context.newPage()
    await signIn(page)
    await server.start({ AGENTRQ_AUTHN_ENABLED: '' })
    try {
      expect(await me(context)).toBe(401)
      await page.goto(`${server.url}/login`)
      await expect(page.getByTestId('no-provider-sign-in')).toHaveText('Signing in with a provider is not available on this server. Ask whoever runs it.')
      await expect(button(page)).toHaveCount(0)
      await expect(page.getByPlaceholder('Paste access token...')).toBeVisible()
    } finally {
      await server.start()
    }
    // The open page ended the session, so they sign in once more.
    await signIn(page)
  })
})
