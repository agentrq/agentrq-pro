// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdtempSync, rmSync } from 'node:fs'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { clientAddress, openSidebar } from '../../agentrq/qa/lib/app.js'
import { goodKey } from '../../agentrq/qa/lib/license.js'

// People sign in with a provider, on the real sign-in add-on. The run's shared
// server has AgentRQ's stand-in for one, and the first start with this one on
// moves the accounts the other checks write: so these run a server of their
// own, which serves the web app built into it.

const SECRET = 'qa-client-secret'
const API = '/api/v1'

const listen = (server) => new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve(server.address().port)))
const close = (server) => new Promise((resolve) => { server.close(resolve); server.closeAllConnections() })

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

// The add-on's server. start(env) stops the one that runs and starts it again
// on the same database, as an operator's restart does.
async function newServer() {
  const probe = createServer()
  const port = await listen(probe)
  await close(probe)
  const dir = mkdtempSync(join(tmpdir(), 'agentrq-qa-sign-in-'))
  const rootToken = randomBytes(24).toString('hex')
  const secrets = { AGENTRQ_AUTH_ROOT_ACCESS_TOKEN: rootToken, AGENTRQ_AUTH_JWT_SECRET: randomBytes(32).toString('hex'), AGENTRQ_SECRETS_ENCRYPTION_KEY: randomBytes(16).toString('hex') }
  const url = `http://localhost:${port}`
  let child
  const stop = async () => {
    if (!child || child.exitCode !== null || child.signalCode !== null) return
    const gone = new Promise((resolve) => child.once('exit', resolve))
    child.kill('SIGTERM')
    await gone
  }
  const start = async (env = { AGENTRQ_AUTHN_ENABLED: 'true' }) => {
    await stop()
    child = spawn(`exec ${process.env.QA_BACKEND_CMD}`, {
      cwd: dir, shell: true, stdio: ['ignore', 'ignore', process.env.QA_SERVER_LOGS ? 'inherit' : 'ignore'],
      env: {
        PATH: process.env.PATH, HOME: dir, PORT: String(port), AGENTRQ_BASE_URL: url, ...secrets,
        AGENTRQ_SQLITE_DSN: join(dir, 'agentrq.db'), AGENTRQ_STORAGE_DIR: dir,
        AGENTRQ_RATELIMIT_ENABLED: 'false', AGENTRQ_DDOS_ENABLED: 'false', AGENTRQ_TRUSTED_PROXIES: '127.0.0.1,::1',
        AGENTRQ_LICENSE_EDITION: 'commercial', AGENTRQ_LICENSE_KEY: goodKey, ...env,
      },
    })
    await expect.poll(async () => {
      if (child.exitCode !== null) throw new Error(`the server ended with ${child.exitCode}: run with QA_SERVER_LOGS=1`)
      return fetch(`${url}${API}/auth/config`).then((r) => r.status, () => 0)
    }, { timeout: 60_000 }).toBe(200)
  }
  return { url, rootToken, start, end: async () => { await stop(); rmSync(dir, { recursive: true, force: true }) } }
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
    }
    const field = (name) => page.getByTestId(`config-authn.oauth2Providers.0.${name}`)
    const saveAs = async (reason) => {
      await page.getByTestId('config-save').click()
      await page.getByTestId('config-reason').fill(reason)
      await page.getByTestId('config-reason-confirm').click()
    }
    await open()
    await expect(page.getByTestId('config-block-help')).toContainText('While this is off, only the root access token signs in.')
    await expect(page.getByTestId('config-authn.enabled'), 'held on by the variable').toBeDisabled()
    await expect(page.getByTestId('config-callback-url').locator('code')).toHaveText([
      `${server.url}${API}/auth/github/callback`, `${server.url}${API}/auth/google/callback`, `${server.url}${API}/auth/oauth2/acme/callback`,
    ])
    await expect(field('clientSecret')).toHaveValue('')
    await expect(field('clientSecret')).toHaveAttribute('placeholder', 'Set. Type a new value to replace it')
    expect(JSON.stringify(await block(context, 'authn'))).not.toContain(SECRET)

    // One nobody could sign in with is refused, naming the setting.
    await field('tokenUrl').fill('http://acme.example/token')
    await saveAs('A wrong address')
    await expect(page.getByTestId('config-error')).toContainText('authn.oauth2Providers[0].tokenUrl')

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
