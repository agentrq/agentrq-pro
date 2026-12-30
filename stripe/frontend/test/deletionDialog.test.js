// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** What asks to delete an account or an organization, and offers to cancel its subscription instead. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, reactive } from 'vue'
import addOn from '../index.js'

const ACME = { organizationId: '00000000001', name: 'Acme', standing: 'runs', until: '2027-02-10T12:00:00Z' }
const TRIAL = { ...ACME, organizationId: '00000000002', name: 'Beta', trial: true, until: '2027-01-13T12:00:00Z' }
const LATE = { organizationId: '00000000003', name: 'Gamma', standing: 'late' }
const HAND = { organizationId: '00000000004', name: 'Delta', standing: 'byHand' }
const ELSEWHERE = { organizationId: '00000000006', name: 'Zeta', standing: 'elsewhere' }
const OVER = { ...ACME, organizationId: '00000000005', name: 'Eta', standing: 'canceled', until: '2027-03-01T12:00:00Z' }
const NO_REFUND = 'There is no refund for unused days, except where the law gives you that right.'

const json = (body, status = 200) => ({ ok: status < 400, status, headers: new Headers(), json: async () => body })
const settled = () => new Promise((r) => setTimeout(r, 0))

describe('the dialog before a deletion', () => {
  let app, page, props, closed, confirmed, has, cancels
  beforeEach(() => {
    has = async () => json({ subscriptions: [ACME] })
    cancels = async (url, init) => json(JSON.parse(init.body))
    vi.stubGlobal('fetch', vi.fn((url, init) => (url.endsWith('/cancel') ? cancels(url, init) : has())))
    closed = vi.fn()
    confirmed = vi.fn()
  })
  afterEach(() => {
    app.unmount()
    page.remove()
    vi.unstubAllGlobals()
  })

  const open = async (subscriptions, organizationId) => {
    if (subscriptions) has = async () => json({ subscriptions })
    page = document.createElement('div')
    document.body.append(page)
    props = reactive({ show: false, title: 'Delete it?', confirmText: 'Acme', confirmLabel: 'Delete it all', organizationId })
    app = createApp({ render: () => h(addOn.deletionDialog, { ...props, onClose: closed, onConfirm: confirmed }, () => h('p', 'All goes.')) })
    app.mount(page)
    await settled()
    props.show = true
    await settled()
  }
  const one = (name) => page.querySelector(`[data-test="${name}"]`)
  // With a space after each block, as it is read.
  const said = (name) => {
    const read = one(name)?.cloneNode(true)
    read?.querySelectorAll('p, h4, li, div, label').forEach((e) => e.append(' '))
    return read?.textContent.replace(/\s+/g, ' ').trim()
  }
  const button = (label) => [...page.querySelectorAll('button')].find((b) => b.textContent.trim() === label)
  const type = async (text) => {
    one('confirm-text').value = text
    one('confirm-text').dispatchEvent(new Event('input'))
    await nextTick()
  }
  const press = async (name) => {
    one(name).click()
    await settled()
  }
  const asked = () => fetch.mock.calls.filter(([url]) => url.endsWith('/cancel')).map(([url, init]) => [url, init.body])

  it('is the usual one where no subscription ends', async () => {
    await open([])
    expect(one('deletion-cancel')).toBeNull()
    expect(one('deletion-now')).toBeNull()
    expect(page.textContent).toContain('All goes.')
    expect(button('Cancel')).toBeTruthy()
    await type('Acme')
    button('Delete it all').click()
    expect(confirmed).toHaveBeenCalledOnce()
    button('Cancel').click()
    expect(closed).toHaveBeenCalledOnce()
  })

  it('offers to cancel first, and to delete beside it', async () => {
    await open([{ ...ACME, dataDays: 14 }])
    expect(said('deletion-told')).toBe(`${NO_REFUND} If you want, you can keep your subscription until February 10, 2027 and use the time you paid for.`)
    expect(said('deletion-cancel')).toBe('Cancel the subscription Recommended Nothing is charged any more, and everything works until February 10, 2027. Nothing is deleted now. After that we email you, and your data is deleted 14 days after that email at the earliest. You can delete it yourself at any time before. Cancel the subscription')
    expect(said('deletion-now')).toBe('Delete now All goes. Type Acme to confirm. Delete it all')
    expect(one('deletion-cancel').compareDocumentPosition(one('deletion-now'))).toBe(Node.DOCUMENT_POSITION_FOLLOWING)
    expect(button('Cancel')).toBeUndefined()
  })

  it('deletes once the phrase is typed, and asks nothing more', async () => {
    await open()
    expect(one('deletion-confirm').disabled).toBe(true)
    await type('Acm')
    expect(one('deletion-confirm').disabled).toBe(true)
    await type('Acme')
    await press('deletion-confirm')
    expect(confirmed).toHaveBeenCalledOnce()
    expect(asked()).toEqual([])
    await press('deletion-close')
    expect(closed).toHaveBeenCalledOnce()
    one('modal-close').click()
    expect(closed).toHaveBeenCalledTimes(2)
    // It is typed anew each time.
    props.show = false
    await settled()
    props.show = true
    await settled()
    expect(one('confirm-text').value).toBe('')
  })

  it('cancels in one step, says until when it works and how to take it back', async () => {
    await open([{ ...ACME, waits: true }], ACME.organizationId)
    expect(said('deletion-cancel')).toContain('Nothing is deleted now. A change that you planned is taken back first. After that your data stays until you delete it.')
    let answer
    cancels = () => new Promise((r) => { answer = r })
    one('deletion-cancel-button').click()
    await settled()
    expect(said('deletion-cancel-button')).toBe('Cancelling…')
    expect(one('deletion-cancel-button').disabled).toBe(true)
    await type('Acme')
    expect(one('deletion-confirm').disabled).toBe(true)
    // Opened again meanwhile, it is not read before that is over.
    const reads = fetch.mock.calls.length
    props.show = false
    await settled()
    props.show = true
    await settled()
    expect(fetch.mock.calls).toHaveLength(reads)
    answer(json({ until: '2027-02-11T12:00:00Z' }))
    await settled()
    expect(asked()).toEqual([['/api/v1/billing/founded/00000000001/cancel', '{"until":"2027-02-10T12:00:00Z"}']])
    expect(one('deletion-cancel')).toBeNull()
    expect(said('deletion-told')).toBe(`Your subscription is cancelled. Everything works until February 11, 2027, and nothing more is charged. ${NO_REFUND} After that your data stays until you delete it. To keep it after all, open Billing before then and choose Manage subscription.`)
    expect(document.activeElement).toBe(one('deletion-told'))
    expect(one('deletion-now')).not.toBeNull()
  })

  it('says nothing of a refund in a trial', async () => {
    await open([TRIAL])
    expect(said('deletion-told')).toBe('If you want, you can go on using the trial until January 13, 2027, and pay nothing.')
    await press('deletion-cancel-button')
    expect(said('deletion-told')).toBe('Your trial is cancelled. Everything works until January 13, 2027, and you pay nothing. After that your data stays until you delete it. To keep it after all, open Billing in Beta before then and choose Manage subscription.')
  })

  it.each([
    ['late', LATE, 'The last payment of your subscription did not go through, so there is no paid time left to use.'],
    ['in another Stripe account', ELSEWHERE, 'Your subscription is in another Stripe account than the one this server uses now, so deleting does not end it. Before you delete, ask the people who run this server to cancel it there, or you may be charged again.'],
    ['made by hand', HAND, `Your subscription was set up in Stripe itself, so it cannot be cancelled here. ${NO_REFUND} To use the time you paid for, ask the people who run this server to cancel it, and delete nothing until then.`],
  ])('offers nothing for one that is %s, and still deletes', async (_, of, says) => {
    await open([of])
    expect(said('deletion-told')).toBe(says)
    expect(one('deletion-cancel')).toBeNull()
    await type('Acme')
    expect(one('deletion-confirm').disabled).toBe(false)
  })

  it('names each of several, and cancels all that can be', async () => {
    await open([ACME, TRIAL, LATE, HAND, OVER])
    expect(said('deletion-told')).toBe(`${NO_REFUND} If you want, you can keep each subscription until its date and use the time you paid for.` +
      ' Acme: paid until February 10, 2027 Beta: trial until January 13, 2027 Gamma: the last payment did not go through, so there is no paid time left to use' +
      ' Delta: set up in Stripe itself, so ask the people who run this server to cancel it Eta: cancelled, works until March 1, 2027')
    expect(said('deletion-cancel-button')).toBe('Cancel the 2 subscriptions')
    expect(said('deletion-cancel')).toContain('everything works until the date of each.')
    // One of them fails: that alone is asked for again.
    cancels = async (url, init) => (url.includes(TRIAL.organizationId) ? json({ error: { message: 'Stripe did not answer. Nothing changed; try again.' } }, 424) : json(JSON.parse(init.body)))
    has = async () => json({ subscriptions: [{ ...ACME, standing: 'canceled' }, TRIAL, LATE, HAND, OVER] })
    await press('deletion-cancel-button')
    expect(said('deletion-error')).toBe('Beta: Stripe did not answer. Nothing changed; try again.')
    expect(said('deletion-cancel-button')).toBe('Cancel the subscription of Beta')
    cancels = async (url, init) => json(JSON.parse(init.body))
    await press('deletion-cancel-button')
    expect(one('deletion-error')).toBeNull()
    expect(asked()).toHaveLength(3)
    expect(said('deletion-after')).toBe('After that your data stays until you delete it. To keep one after all, open Billing in its organization before then and choose Manage subscription.')
  })

  it('says of several trials that they can be used, and of others that they end', async () => {
    await open([TRIAL, { ...TRIAL, organizationId: '00000000009' }])
    expect(said('deletion-told')).toMatch(/^If you want, you can go on using each trial until its date, and pay nothing\. Beta/)
    app.unmount()
    page.remove()
    await open([LATE, ELSEWHERE])
    expect(said('deletion-told')).toBe('What you delete has these subscriptions: Gamma: the last payment did not go through, so there is no paid time left to use' +
      ' Zeta: in another Stripe account, which deleting does not end: ask the people who run this server to cancel it there first, or you may be charged again')
  })

  it('is about the one organization that is deleted', async () => {
    await open([ACME, TRIAL], TRIAL.organizationId)
    expect(said('deletion-told')).toContain('January 13, 2027')
    expect(one('deletion-subscription')).toBeNull()
  })

  it('says why it was not cancelled, and leaves the deletion possible', async () => {
    await open()
    cancels = async () => { throw new TypeError('Failed to fetch') }
    has = async () => { throw new TypeError('Failed to fetch') }
    await press('deletion-cancel-button')
    expect(said('deletion-error')).toBe('No clear answer came. The subscription may be cancelled, or not: look here again in a few minutes.')
    expect(one('deletion-cancel')).not.toBeNull()
    await type('Acme')
    await press('deletion-confirm')
    expect(confirmed).toHaveBeenCalledOnce()
  })

  it('says that it is still looking, or could not, and looks again', async () => {
    let answer
    has = () => new Promise((r) => { answer = r })
    await open()
    expect(said('deletion-loading')).toBe('Looking for a subscription that would end…')
    answer(json({}, 500))
    await settled()
    expect(said('deletion-unread')).toContain('could not be read.')
    await type('Acme')
    expect(button('Delete it all').disabled).toBe(false)
    has = async () => json({ subscriptions: [ACME] })
    await press('deletion-retry')
    expect(one('deletion-cancel')).not.toBeNull()
  })

  it('takes the later of two reads, whichever is answered last', async () => {
    const answers = []
    has = () => new Promise((resolve, reject) => { answers.push({ resolve, reject }) })
    await open()
    expect(answers).toHaveLength(2)
    answers[1].resolve(json({ subscriptions: [ACME] }))
    await settled()
    answers[0].reject(new TypeError('Failed to fetch'))
    await settled()
    expect(one('deletion-cancel')).not.toBeNull()
    props.show = false
    await settled()
    props.show = true
    await settled()
    props.show = false
    await settled()
    props.show = true
    await settled()
    answers[3].resolve(json({ subscriptions: [ACME] }))
    await settled()
    answers[2].resolve(json({ subscriptions: [] }))
    await settled()
    expect(one('deletion-cancel')).not.toBeNull()
  })
})
