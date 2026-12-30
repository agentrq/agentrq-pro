// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The teams that somebody without a plan can export, on Billing and on the page of a member. */

import { afterEach, describe, expect, it, vi } from 'vitest'
import { createApp } from 'vue'
import NoPlanView from '../views/NoPlanView.vue'

const { listTeams } = vi.hoisted(() => ({ listTeams: vi.fn() }))
vi.mock('../../../teams/frontend/api', () => ({ listTeams }))

const settled = async () => { for (let i = 0; i < 4; i++) await new Promise((r) => setTimeout(r, 0)) }
let app, page, asked
async function open() {
  asked = []
  vi.stubGlobal('fetch', vi.fn(async (url) => { asked.push(url); return new Response('{}', { status: 500 }) }))
  page = document.createElement('div')
  document.body.append(page)
  app = createApp(NoPlanView)
  app.mount(page)
  await settled()
}
afterEach(() => {
  app.unmount()
  page.remove()
  vi.unstubAllGlobals()
})

describe('the exports of teams without a plan', () => {
  it('has a button for each, which asks for that team', async () => {
    listTeams.mockResolvedValue({ teams: [{ id: 't1', name: 'Engines' }, { id: 't2', name: 'Looms' }] })
    await open()
    expect(page.textContent).toContain('Your organization has no active plan.')
    const rows = [...page.querySelectorAll('[data-test="team-export"]')]
    expect(rows.map((r) => r.querySelector('p').textContent)).toEqual(['Engines', 'Looms'])
    rows[1].querySelector('[data-test="export-data"]').click()
    await settled()
    expect(asked.filter((url) => url.includes('export'))).toEqual(['/api/v1/data/team/export?of=t2'])
  })

  // Nobody is to believe that there is nothing to export.
  it.each([500, undefined])('says that they could not be loaded, with a way to try again (%s)', async (status) => {
    listTeams.mockRejectedValue(Object.assign(new Error('away'), { status }))
    await open()
    expect(page.querySelector('[data-test="team-exports-error"]').textContent).toContain('Your teams could not be loaded')
    listTeams.mockResolvedValue({ teams: [{ id: 't1', name: 'Engines' }] })
    page.querySelector('[data-test="team-exports-retry"]').click()
    await settled()
    expect([page.querySelector('[data-test="team-exports-error"]'), page.querySelectorAll('[data-test="team-export"]').length]).toEqual([null, 1])
  })

  it.each([
    ['is in none', () => listTeams.mockResolvedValue({ teams: [] })],
    ['has no Teams on this server', () => listTeams.mockRejectedValue(Object.assign(new Error('not found'), { status: 404 }))],
    ['is refused it, as the server does not know it', () => listTeams.mockRejectedValue(Object.assign(new Error('closed'), { status: 403 }))],
  ])('says nothing to whoever %s', async (_, given) => {
    given()
    await open()
    expect(page.querySelector('[data-test="team-exports"]')).toBeNull()
  })
})
