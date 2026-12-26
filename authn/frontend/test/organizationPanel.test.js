// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The person's organization on their Settings page: read, shown, never changed. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import addOn from '../index.js'

const personal = {
  id: '00000000018', name: 'Personal', plan: 'free',
  members: [{ userId: '00000000007', name: 'Ada', email: 'ada@example.com', picture: '', role: 'admin' }],
}
const answer = (organization) => ({ ok: true, status: 200, json: async () => ({ organization }) })
const [tab] = addOn.accountSettingsTabs
const settled = () => new Promise((r) => setTimeout(r, 0))

describe('the Organization tab', () => {
  beforeEach(() => vi.stubGlobal('fetch', vi.fn().mockResolvedValue(answer(personal))))
  let app, page
  afterEach(() => {
    app?.unmount()
    vi.unstubAllGlobals()
  })

  const open = async () => {
    page = document.createElement('div')
    app = createApp(tab.component)
    app.mount(page)
    await settled()
  }
  const one = (name) => page.querySelector(`[data-test="${name}"]`)
  const text = (name) => [...page.querySelectorAll(`[data-test="${name}"]`)].map((e) => (e.tagName === 'INPUT' ? e.value : e.textContent))

  it('comes after the profile', () => {
    expect(tab).toMatchObject({ id: 'organization', label: 'Organization', after: 'profile' })
  })

  it('shows the name, the plan and the people with their role', async () => {
    await open()
    expect(fetch.mock.calls.map(([url]) => url)).toEqual(['/api/v1/organization'])
    expect(text('organization-name')).toEqual(['Personal'])
    expect(text('organization-plan')).toEqual(['Free'])
    expect(text('organization-member')).toEqual(['AAdaada@example.comAdmin'])
  })

  it('names a person with no name by their address, once', async () => {
    fetch.mockResolvedValue(answer({ ...personal, members: [{ ...personal.members[0], name: '', role: 'member' }] }))
    await open()
    expect(text('organization-member')).toEqual(['Aada@example.comMember'])
  })

  it('offers nothing to change, buy or add', async () => {
    await open()
    expect(page.querySelectorAll('button, a, select, input:not([readonly])')).toHaveLength(0)
    expect(page.textContent).not.toMatch(/upgrade|buy|invite|add|seat/i)
  })

  it('says when it could not be loaded, and tries again', async () => {
    fetch.mockResolvedValue({ ok: false, status: 500, json: async () => ({}) })
    await open()
    expect(one('organization-error').textContent).toContain('could not be loaded')
    fetch.mockResolvedValue(answer(personal))
    one('organization-retry').click()
    await nextTick()
    expect(page.textContent).toContain('Loading')
    await settled()
    expect(text('organization-name')).toEqual(['Personal'])
    expect(one('organization-error')).toBeNull()
  })
})
