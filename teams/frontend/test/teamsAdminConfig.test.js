// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Teams' block on the server's config page: listed under Add-ons, with every
 * other add-on, on or off, and with its help.
 */

import { describe, it, expect, vi, afterEach } from 'vitest'
import { createApp, h, nextTick } from 'vue'

vi.mock('vue-router', () => ({
  useRouter: () => ({ replace: vi.fn(), push: vi.fn() }),
  useRoute: () => ({ path: '/admin/config', query: {} }),
}))

const { default: AdminConfigView } = await import('../../../agentrq/frontend/src/views/AdminConfigView.vue')

const RouterLink = { props: ['to'], setup: (props, { slots }) => () => h('a', { href: props.to }, slots.default?.()) }

let app
afterEach(() => {
  app?.unmount()
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

async function mount(configurations) {
  vi.stubGlobal('fetch', vi.fn((url) => Promise.resolve(url === '/admin/v1/configurations'
    ? new Response(JSON.stringify({ configurations }), { status: 200 })
    : new Response(JSON.stringify({ error: { message: 'not found' } }), { status: 404 }))))
  const el = document.createElement('div')
  document.body.append(el)
  app = createApp({ render: () => h(AdminConfigView) })
  app.component('RouterLink', RouterLink)
  app.mount(el)
  await new Promise((r) => setTimeout(r, 0))
  await nextTick()
  return el
}

describe('Teams on the server\'s config page', () => {
  it.each([true, false])('is listed under Add-ons with the others, enabled: %s', async (enabled) => {
    const el = await mount([
      { key: 'skills', value: {} },
      { key: 'projects', value: { enabled: false }, addon: { name: 'projects' } },
      { key: 'teams', value: { enabled, maxTeamsPerUser: 0 }, addon: { name: 'teams' } },
      { key: 'webhooks', value: { enabled: false }, addon: { name: 'webhook' } },
    ])
    const groups = [...el.querySelectorAll('[data-test="config-tab-select"] optgroup')]
    expect(groups.map((g) => [g.label, [...g.querySelectorAll('option')].map((o) => o.textContent.trim())])).toEqual([
      ['Features', ['Skills']],
      ['Add-ons', ['Projects', 'Teams', 'Webhooks']],
      ['Versions', ['History']],
    ])
    el.querySelector('[data-test="config-tab-teams"]').click()
    await nextTick()
    expect(el.querySelector('[data-test="panel-help"]').textContent).toContain('Teams let accounts read')
    expect(el.querySelector('[data-test="config-teams.enabled"]')).not.toBeNull()
    expect(el.textContent).toContain('Gives accounts teams to share workspaces with.')
  })

  it('says that 0 turns invitations off, where an empty field is no cap elsewhere', async () => {
    const el = await mount([{ key: 'teams', value: { enabled: true, maxInvitesPerDay: 0, maxInvitesPerUserPerDay: 0, maxTeamsPerUser: 0, maxSkillsPerWorkspace: 0 }, addon: { name: 'teams' } }])
    el.querySelector('[data-test="config-tab-teams"]').click()
    await nextTick()
    const field = (key) => el.querySelector(`[data-test="config-teams.${key}"]`)
    expect(el.textContent).toContain('0 turns invitations off.')
    expect(field('maxInvitesPerDay').value).toBe('0')
    expect(['maxInvitesPerUserPerDay', 'maxTeamsPerUser', 'maxSkillsPerWorkspace'].map((key) => [field(key).value, field(key).placeholder]))
      .toEqual([['', 'No cap'], ['', 'No cap'], ['', '100']])
  })
})
