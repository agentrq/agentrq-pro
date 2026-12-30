// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp } from 'vue'
import { accountSettingsTabs, keptAtDeletion } from '../../../agentrq/frontend/src/addons'
import { closedAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import addOn from '../index.js'
import NoPlanView from '../views/NoPlanView.vue'

const { fetchUser, fetchAccounts, fetchOrganization } = vi.hoisted(() => ({ fetchUser: vi.fn(), fetchAccounts: vi.fn(), fetchOrganization: vi.fn() }))
vi.mock('../../../agentrq/frontend/src/api', async (original) => ({ ...await original(), fetchUser }))
vi.mock('../../../authn/frontend/api', async (original) => ({ ...await original(), fetchAccounts, fetchOrganization }))

// Bob's own organization, and Ada's, which he is a member of.
const OWN = { accountId: 'bob', name: 'Bob', role: 'admin', founder: true }
const HERS = { accountId: 'hers', name: 'Ada', role: 'member' }
const BILLING = { path: '/settings', query: { tab: 'addon-stripe-billing' } }
const ORGANIZATION = { path: '/settings', query: { tab: 'addon-authn-organization' } }

const on = (account) => fetchUser.mockResolvedValue({ id: 'bob', accountId: account })
const goes = (path, query = {}) => addOn.shell.landing({ path, query })
const tabs = () => accountSettingsTabs([addOn]).map((t) => t.id)
const drawn = (component) => {
  const el = document.createElement('div')
  const app = createApp(component)
  app.mount(el)
  const text = el.textContent.trim()
  app.unmount()
  return text
}

beforeEach(() => fetchAccounts.mockResolvedValue([OWN, HERS]))
afterEach(() => {
  vi.resetAllMocks()
  addOn.shell.forgetPerson()
  closedAccount.value = null
  useToasts().toasts.value.splice(0)
})

describe('Billing and who is a member', () => {
  it('has no Billing for a member: no tab, and nowhere to open it', async () => {
    on('hers')
    expect(await goes('/settings')).toBeUndefined()
    expect(tabs()).toEqual([])
    expect(await goes('/settings', BILLING.query)).toEqual(ORGANIZATION)
    expect(await goes('/billing')).toEqual(ORGANIZATION)
    expect(await goes('/no-plan')).toBe('/')
  })

  it('is the page of its own address', async () => {
    const page = addOn.pages.find((p) => p.path === '/no-plan')
    expect((await page.component()).default).toBe(NoPlanView)
  })
  it('tells a member whose organization has no plan that, and nothing else', async () => {
    on('hers')
    closedAccount.value = { message: 'closed', pages: ['/billing', '/no-plan'] }
    expect(await goes('/billing')).toBe('/no-plan')
    expect(await goes('/settings', BILLING.query)).toBe('/no-plan')
    expect(await goes('/no-plan')).toBeUndefined()
    expect(drawn(NoPlanView)).toBe('Your organization has no active plan. An admin can change that.')
  })

  it('shows it to the same person where they are an admin, also after a switch', async () => {
    on('hers')
    await goes('/settings')
    expect(tabs()).toEqual([])
    for (const account of ['bob', undefined]) {
      on(account) // none is their own
      expect(await goes('/settings', BILLING.query)).toBeUndefined()
      expect(await goes('/billing')).toBeUndefined()
      expect(tabs()).toEqual(['addon-stripe-billing'])
    }
    expect(await goes('/no-plan')).toBe('/billing')
  })

  it('tells who an email sends here as a member of another organization where to look', async () => {
    on('hers')
    const { toasts } = useToasts()
    fetchOrganization.mockRejectedValue(new Error('away'))
    expect(await goes('/settings', { ...BILLING.query, organization: 'bobs' })).toEqual(ORGANIZATION)
    fetchOrganization.mockResolvedValue({ id: 'adas' })
    expect(await goes('/settings', { ...BILLING.query, organization: 'adas' })).toEqual(ORGANIZATION)
    expect(toasts.value).toEqual([])
    expect(await goes('/settings', { ...BILLING.query, organization: 'bobs' })).toEqual(ORGANIZATION)
    expect(toasts.value.map((t) => t.message)).toEqual(['Your email was about another organization. Switch to it in your profile menu to see its Billing.'])
  })

  it('says before a deletion that a subscription is lost with it, to whom an organization is their own', async () => {
    const says = () => keptAtDeletion([addOn])
    const LOST = 'A subscription of your deleted organization ends today, and the rest of the trial, or of the time paid for, is lost: there is no refund for it, except where the law gives you that right. To use it, cancel the subscription instead. '
    const records = says()
    expect(records).toMatch(/^Billing records /)
    // Also while they work in another's.
    for (const account of ['bob', 'hers']) {
      on(account)
      await goes('/settings')
      expect(says().startsWith(LOST)).toBe(true)
    }
    // An admin of another's only: that one goes on without them.
    fetchAccounts.mockResolvedValue([{ ...HERS, role: 'admin' }])
    await goes('/settings')
    expect(says()).toBe(records)
    // Not known: said rather than not.
    fetchAccounts.mockRejectedValue(new Error('away'))
    await goes('/settings')
    expect(says().startsWith(LOST)).toBe(true)
    addOn.shell.forgetPerson()
    expect(says()).toBe(records)
  })

  it('asks only on the pages it is about, and keeps what it read while nobody answers', async () => {
    expect(await goes('/tasks')).toBeUndefined()
    expect(fetchAccounts).not.toHaveBeenCalled()
    on('hers')
    await goes('/settings')
    fetchAccounts.mockRejectedValue(new Error('away'))
    expect(await goes('/billing')).toBeUndefined()
    expect(tabs()).toEqual([])
    addOn.shell.forgetPerson()
    expect(tabs()).toEqual(['addon-stripe-billing'])
  })
})
