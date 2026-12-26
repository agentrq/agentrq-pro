// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { clientAddress } from '../../agentrq/qa/lib/app.js'
import { newServer } from '../../qa/server.js'

// An admin sets a limit on the page, and the next one is refused. Limits needs
// the real sign-in add-on, which the run's shared server does not have.

let server

const refusal = (what, n, free) => `Your organization has reached its limit of ${what} (${n}). ${free} first, or ask the admin of this server for more.`

async function signedIn(browser, path) {
  const context = await browser.newContext()
  const res = await context.request.post(`${server.url}${path}`, { headers: { 'X-Real-IP': clientAddress() }, data: { rootToken: server.rootToken } })
  expect(res.status(), await res.text()).toBe(200)
  return context
}

// Connects a machine as agentrqd does: with a code its person asks for.
async function connect(person) {
  const { code } = await (await person.request.post(`${server.url}/api/v1/machines/codes`, { data: {} })).json()
  const res = await person.request.post(`${server.url}/api/v1/machines/enroll`, { data: { code, name: 'box', hostname: 'box', os: 'linux', arch: 'amd64', version: '0.31.0' } })
  return { status: res.status(), message: (await res.json()).error?.message }
}

test.describe('limits', () => {
  test.beforeAll(async () => {
    server = await newServer()
    await server.start({ AGENTRQ_AUTHN_ENABLED: 'true', AGENTRQ_LIMITS_ENABLED: 'true', AGENTRQ_AUTH_ROOT_LOGIN_ENABLED: 'true' })
  })
  test.afterAll(() => server?.end())

  test('an admin limits the machines, the next one is refused, and the limit is removed again', async ({ browser }) => {
    const admin = await signedIn(browser, '/auth/admin/login')
    const person = await signedIn(browser, '/api/v1/auth/root/login')
    expect((await connect(person)).status, 'while nothing is limited').toBe(201)

    const page = await admin.newPage()
    await page.goto(`${server.url}/admin/limits`)
    await expect(page.getByRole('heading', { name: 'Limits', exact: true })).toBeVisible()
    await expect(page.getByTestId('limits-empty')).toBeVisible()
    await page.getByRole('button', { name: 'Add limit' }).click()
    await page.getByRole('menuitem', { name: 'Machines' }).click()
    const field = page.getByLabel('Machines', { exact: true })
    await expect(field).toBeFocused()
    await field.fill('many')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('alert')).toContainText('Type a whole number')
    await field.fill('1')
    await field.press('Enter')
    await expect(page.getByText('Limits saved.')).toBeVisible()

    expect(await connect(person)).toEqual({ status: 403, message: refusal('machines', 1, 'Remove one') })

    await page.reload()
    await expect(field).toHaveValue('1')
    await page.getByRole('button', { name: 'Remove Machines' }).click()
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Limits saved.')).toBeVisible()
    await expect(page.getByTestId('limits-empty')).toBeVisible()
    expect((await connect(person)).status, 'once the limit is removed').toBe(201)
    await admin.close()
    await person.close()
  })
})
