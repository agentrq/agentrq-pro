// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The line at sign-up on the emails from the team. */

import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createApp } from 'vue'
import addOn from '../index.js'

const settled = async () => { for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })
let app, page, answer, calls

beforeEach(() => {
  calls = []
  vi.stubGlobal('fetch', vi.fn(async (url) => {
    calls.push(url)
    return answer()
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
const said = () => page.textContent.replace(/\s+/g, ' ').trim()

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
  expect(calls[0]).toBe('/api/v1/public/addons/stripe/emails')
})
