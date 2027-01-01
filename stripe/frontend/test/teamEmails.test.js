// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The emails from the team: the person's own switch, and the line at sign-up. */

import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createApp } from 'vue'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import addOn from '../index.js'

const { toasts } = useToasts()
const settled = async () => { for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })
let app, page, answer, calls

beforeEach(() => {
  calls = []
  toasts.value = []
  vi.stubGlobal('fetch', vi.fn(async (url, init) => {
    calls.push([init?.method ?? 'GET', url, init?.body])
    return answer(init)
  }))
})
afterEach(() => {
  app.unmount()
  page.remove()
  vi.unstubAllGlobals()
})

async function open(component) {
  page = document.createElement('div')
  document.body.append(page)
  app = createApp(component)
  app.mount(page)
  await settled()
}
const one = (name) => page.querySelector(`[data-test="${name}"]`)
const said = () => page.textContent.replace(/\s+/g, ' ').trim()

it('shows what the person chose, and changes it once the server has', async () => {
  let on = true
  answer = (init) => {
    if (init?.method === 'PUT') on = JSON.parse(init.body).on
    return json({ offered: true, on })
  }
  await open(addOn.notificationSettings)
  const toggle = one('team-emails-switch')
  expect(toggle.getAttribute('aria-checked')).toBe('true')
  expect(said()).toContain('signing in, invitations, payments, the end of a trial and the deletion of data')
  toggle.click()
  await settled()
  expect([toggle.getAttribute('aria-checked'), calls.at(-1)]).toEqual(['false', ['PUT', '/api/v1/team-emails', '{"on":false}']])
  answer = () => json({}, 500)
  toggle.click()
  await settled()
  expect([toggle.getAttribute('aria-checked'), toggle.disabled, toasts.value[0].message]).toEqual(['false', false, 'That did not work. Try again.'])
})

it('is not there where there are no such emails', async () => {
  for (const nothing of [() => json({}, 404), () => json({ offered: false, on: false })]) {
    app?.unmount()
    page?.remove()
    answer = nothing
    await open(addOn.notificationSettings)
    expect(said()).toBe('')
  }
})

it('says that it cannot be read', async () => {
  answer = () => json({}, 400)
  await open(addOn.notificationSettings)
  expect([said(), one('team-emails-switch')]).toEqual([expect.stringContaining('Could not read this setting.'), null])
})

it('tells whoever signs up, where there are any', async () => {
  for (const [what, want] of [
    [() => json({ offered: true }), 'We may email you about AgentRQ: news, tips and questions. You can unsubscribe at any time.'],
    [() => json({ offered: false }), ''], [() => json({}, 404), ''], [() => { throw new TypeError('away') }, ''],
  ]) {
    app?.unmount()
    page?.remove()
    answer = what
    await open(addOn.signUpNote)
    expect(said()).toBe(want)
  }
  expect(calls[0][1]).toBe('/api/v1/public/addons/stripe/emails')
})
