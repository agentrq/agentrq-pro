// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The person's organization on their Settings page: read, shown, and deleted by who may. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { forgetUser } from '../../../agentrq/frontend/src/api'
import addOn from '../index.js'
import '../../../agentrq/frontend/src/addons'
import { bundledAddOns, setRegisteredAddOns } from '../../../agentrq/frontend/src/addOnRegistry'
import { switchAccount } from '../../../agentrq/frontend/src/composables/useAccountSwitch'

const toasted = vi.fn()
vi.mock('../../../agentrq/frontend/src/composables/useAccountSwitch', () => ({ switchAccount: vi.fn() }))
vi.mock('../../../agentrq/frontend/src/composables/useToasts', () => ({ useToasts: () => ({ notifyError: toasted }) }))

const personal = {
  id: '00000000018', name: 'Personal', plan: 'licensed',
  members: [{ userId: '00000000007', name: 'Ada', email: 'ada@example.com', picture: '', role: 'admin', founder: true }],
}
const answer = (organization) => ({ ok: true, status: 200, json: async () => ({ organization }) })
const [tab] = addOn.accountSettingsTabs
const settled = () => new Promise((r) => setTimeout(r, 0))

// The server's answers: organization for the tab's own read, and who is signed in.
const ada = { ok: true, status: 200, json: async () => ({ id: '00000000007', name: 'Ada' }) }
const serve = (organization, user = async () => ada) => vi.fn((url) => (url.endsWith('/auth/user') ? user() : organization()))
const asked = () => fetch.mock.calls.map(([url]) => url).filter((url) => !url.endsWith('/auth/user'))
afterEach(() => forgetUser())

describe('the Organization tab', () => {
  let app, page, reply
  beforeEach(() => {
    reply = answer(personal)
    vi.stubGlobal('fetch', serve(async () => reply))
  })
  afterEach(() => {
    app?.unmount()
    page?.remove()
    vi.unstubAllGlobals()
  })

  const open = async () => {
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(tab.component)
    app.mount(page)
    await settled()
  }
  const one = (name) => page.querySelector(`[data-test="${name}"]`)
  const text = (name) => [...page.querySelectorAll(`[data-test="${name}"]`)].map((e) => (e.tagName === 'INPUT' ? e.value : e.textContent))

  it('offers to try again where who reads it cannot be told', async () => {
    const served = serve(async () => reply)
    vi.stubGlobal('fetch', (url, init) => (url.endsWith('/auth/user') ? Promise.resolve({ ok: false, status: 500, headers: new Headers(), json: async () => ({}) }) : served(url, init)))
    forgetUser()
    await open()
    expect(one('organization-retry')).not.toBeNull()
    expect(one('organization-name')).toBeNull()
  })

  it('comes after the profile', () => {
    expect(tab).toMatchObject({ id: 'organization', label: 'Organization', after: 'profile' })
  })

  it('shows the name, the plan and the people with their role', async () => {
    await open()
    expect(asked()).toEqual(['/api/v1/organization'])
    expect(text('organization-name')).toEqual(['Personal'])
    expect(text('organization-plan')).toEqual(['Licensed'])
    expect(text('organization-member')).toEqual(['AAda(you)ada@example.comAdmin'])
  })

  it.each([['commercial', 'Licensed (Commercial)'], ['noncommercial', 'Licensed (Noncommercial)']])('names the type of the license: %s', async (licenseType, says) => {
    reply = answer({ ...personal, licenseType })
    await open()
    expect(text('organization-plan')).toEqual([says])
  })

  it('names no plan where another add-on has the plans', async () => {
    reply = answer({ ...personal, plan: 'unknown' })
    await open()
    expect([text('organization-name'), text('organization-plan')]).toEqual([['Personal'], []])
  })

  it('names a person with no name by their address, once', async () => {
    reply = answer({ ...personal, members: [{ ...personal.members[0], name: '', role: 'member' }] })
    await open()
    expect(text('organization-member')).toEqual(['Aada@example.com(you)Member'])
  })

  it('draws a line between people, and says which one is you, or nobody when that is not known', async () => {
    const bea = { userId: '00000000008', name: 'Bea', email: 'bea@example.com', picture: '', role: 'member' }
    reply = answer({ ...personal, members: [bea, ...personal.members] })
    await open()
    // Ada founded it: a role she cannot change. Bea's she can.
    expect(text('organization-role')).toEqual(['Admin'])
    expect(page.querySelector('[data-test="member-role"]').getAttribute('aria-label')).toBe('Role of Bea')
    expect(page.textContent).toContain('(you)')
    expect(one('organization-member').parentElement.classList).toContain('divide-y')
    app.unmount()
    page.remove()

    forgetUser()
    vi.stubGlobal('fetch', serve(async () => reply, async () => ({ ok: false, status: 404 })))
    await open()
    expect(page.textContent).not.toContain('(you)')
  })

  it('offers nothing to change, buy or add', async () => {
    await open()
    expect(page.querySelectorAll('button, a, select, input:not([readonly])')).toHaveLength(0)
    expect(page.textContent).not.toMatch(/upgrade|buy|invite|add|seat/i)
  })

  it('says when it could not be loaded, and tries again', async () => {
    reply = { ok: false, status: 500, json: async () => ({}) }
    await open()
    expect(one('organization-error').textContent).toContain('could not be loaded')
    reply = answer(personal)
    one('organization-retry').focus()
    one('organization-retry').click()
    await nextTick()
    expect(page.textContent).toContain('Loading')
    // The button is gone: the keyboard goes on from the panel.
    expect(document.activeElement).toBe(one('settings-organization'))
    await settled()
    expect(text('organization-name')).toEqual(['Personal'])
    expect(one('organization-error')).toBeNull()
  })
})

describe('the Organization tab while the server is away', () => {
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
    await nextTick()
  }
  const status = (code) => ({ ok: false, status: code, headers: new Headers(), json: async () => ({}) })

  it('says it is waiting and reads it by itself once the server is back', async () => {
    vi.stubGlobal('fetch', serve(vi.fn().mockResolvedValueOnce(status(503)).mockResolvedValue(answer(personal))))
    await open()

    expect(page.textContent).toContain('The server is not available right now. Trying again…')
    expect(page.querySelector('[data-test="organization-retry"]')).toBeNull()
    await vi.waitFor(() => expect(page.querySelector('[data-test="organization-name"]')?.value).toBe('Personal'), { timeout: 5000 })
  })

  it('takes a refusal as the answer, asked for once', async () => {
    vi.stubGlobal('fetch', serve(async () => status(404)))
    await open()
    await new Promise((r) => setTimeout(r, 1200))

    expect(page.querySelector('[data-test="organization-retry"]')).not.toBeNull()
    expect(asked()).toHaveLength(1)
  })
})

describe('deleting the organization', () => {
  let app, page, deletion, organizations
  const deletable = { ...personal, deletable: true }
  const list = { ok: true, status: 200, json: async () => ({ accounts: [{ accountId: '00000000009', name: 'Fay', role: 'member' }] }) }
  const done = { ok: true, status: 204 }
  beforeEach(() => {
    deletion = async () => done
    organizations = async () => list
    switchAccount.mockReset()
    toasted.mockReset()
  })
  afterEach(() => {
    app?.unmount()
    page?.remove()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  const open = async (organization = deletable, user = ada) => {
    vi.stubGlobal('fetch', vi.fn(async (url, init) => {
      if (url.endsWith('/auth/user')) return user
      if (url.endsWith('/organizations')) return organizations()
      return init?.method === 'DELETE' ? deletion() : answer(organization)
    }))
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(tab.component)
    app.component('RouterLink', { props: ['to'], render() { return h('a', { 'data-to': this.to.query.tab }, this.$slots.default()) } })
    app.mount(page)
    await settled()
  }
  const one = (name) => page.querySelector(`[data-test="${name}"]`)
  const button = (label) => [...page.querySelectorAll('[role="dialog"] button')].find((b) => b.textContent.trim() === label)
  const confirm = async (typed) => {
    one('delete-organization').click()
    await nextTick()
    const input = one('confirm-text')
    input.value = typed
    input.dispatchEvent(new Event('input'))
    await nextTick()
    button('Delete organization').click()
    await settled()
    await settled()
  }
  const deleted = () => fetch.mock.calls.filter(([, init]) => init?.method === 'DELETE')

  it('is not offered to who may not', async () => {
    await open(personal)
    expect(one('organization-deletion')).toBeNull()
  })

  it('says what goes and what stays, and offers the export', async () => {
    await open()
    expect(one('organization-deletion').textContent).toContain('your other organizations stay')
    expect(one('organization-export').dataset.to).toBe('profile')
    one('delete-organization').click()
    await nextTick()
    const dialog = page.querySelector('[role="dialog"]').textContent
    expect(dialog).toContain('deleted for good')
    expect(dialog).toContain('Type Personal to confirm.')
    expect(dialog).not.toContain('money')
    expect(one('delete-organization-kept')).toBeNull()
    button('Cancel').click()
    await nextTick()
    expect(page.querySelector('[role="dialog"]')).toBeNull()
  })

  it('says what the add-ons that are on keep, after what goes', async () => {
    const bundle = bundledAddOns()
    setRegisteredAddOns([{ name: 'paid', keptAtDeletion: 'Receipts are kept.' }])
    forgetUser()
    await open(deletable, { ok: true, status: 200, json: async () => ({ id: '00000000007', name: 'Ada', addons: ['paid'] }) })
    one('delete-organization').click()
    await nextTick()
    await vi.waitFor(() => expect(one('delete-organization-kept')?.textContent).toBe('Receipts are kept.'))
    setRegisteredAddOns(bundle)
  })

  it('has an add-on draw the dialog in the place of its own, for this organization', async () => {
    const bundle = bundledAddOns()
    const drawn = (props, { slots }) => h('div', { 'data-test': 'their-dialog' }, [JSON.stringify(props), slots.default()])
    drawn.props = ['show', 'title', 'organizationId', 'confirmText', 'confirmLabel']
    setRegisteredAddOns([{ name: 'plain' }, { name: 'paid', deletionDialog: drawn }])
    forgetUser()
    await open(deletable, { ok: true, status: 200, json: async () => ({ id: '00000000007', name: 'Ada', addons: ['plain', 'paid'] }) })
    one('delete-organization').click()
    await nextTick()
    expect(one('their-dialog').textContent).toContain(`{"show":true,"title":"Delete this organization?","organizationId":"${deletable.organization?.id ?? deletable.id}","confirmText":`)
    expect(one('their-dialog').textContent).toContain('You then work in your other organization.')
    setRegisteredAddOns(bundle)
  })

  it('takes the name typed, deletes, and goes on in the other organization', async () => {
    await open()
    await confirm('Person')
    expect(deleted()).toHaveLength(0)
    one('confirm-text').value = ''
    button('Cancel').click()
    await nextTick()
    await confirm('Personal')
    expect(deleted().map(([url, init]) => [url, init.body])).toEqual([['/api/v1/organization', '{"name":"Personal"}']])
    expect(switchAccount).toHaveBeenCalledWith('00000000009')
    expect(one('delete-organization').disabled).toBe(true)
  })

  it.each([
    ['with the server\'s reason', async () => ({ error: { message: 'other people are in your organization' } }), 'other people are in your organization'],
    ['with none', async () => { throw new Error('not JSON') }, 'Failed to delete the organization'],
  ])('says why it was not deleted, %s, and can be tried again', async (_, json, says) => {
    deletion = async () => ({ ok: false, status: 409, headers: new Headers(), json })
    await open()
    await confirm('Personal')
    expect(toasted).toHaveBeenCalledWith(says)
    expect(switchAccount).not.toHaveBeenCalled()
    expect(one('delete-organization').disabled).toBe(false)
  })

  it('loads the app again where it cannot move on', async () => {
    const reload = vi.fn()
    vi.stubGlobal('location', { ...window.location, reload })
    vi.spyOn(console, 'error').mockImplementation(() => {})
    organizations = async () => ({ ok: false, status: 500, headers: new Headers() })
    await open()
    await confirm('Personal')
    expect(reload).toHaveBeenCalled()
  })
})
