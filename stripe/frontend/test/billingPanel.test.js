// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The Billing tab: what an organization has, and what its admin can do about it. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { closedAccount, noteAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import addOn from '../index.js'

// The sign-in add-on's read of the invitations waiting for the person.
const fetchMyInvitations = vi.hoisted(() => vi.fn())
vi.mock('../../../authn/frontend/api', () => ({ fetchMyInvitations }))

const promises = { month: { newPrice: 'You are told.', reminders: 'By email.' }, year: { newPrice: 'You are told.', reminders: 'By email, each year.' } }
const pro = { promises, id: 2, name: 'Pro', description: 'For work.', trialDays: 7, agentsIncluded: 10, agentsMost: 500, seatMonth: 2000, seatYear: 20000, agentMonth: 100, agentYear: 1000 }
const studio = { ...pro, id: 3, name: 'Studio', description: '', trialDays: 0, seatMonth: 6000, seatYear: 60000, agentMonth: 0 }
const at = '2027-01-27T12:00:00Z'
const renewals = { month: 'I agree that the subscription starts at once and renews by itself every month, and that I pay for it each time, until I cancel.', year: 'I agree that the subscription starts at once and renews by itself every year, and that I pay for it each time, until I cancel.' }
const none = { renewals, status: 'none', plan: null, seats: 0, extraAgents: 0, people: 1, seatsMost: 1000, trialUsed: false, canSubscribe: true, hasCustomer: false, unknownPrice: false, organizationId: '7', offers: [pro] }
const active = { ...none, status: 'active', plan: pro, period: 'month', seats: 1, extraAgents: 5, seatAmount: 2000, agentAmount: 100, paidUntil: at, trialUsed: true, canSubscribe: false, hasCustomer: true, offers: [pro, studio] }
const quote = { atOnce: true, due: 155, dueTaxed: true, dueTotal: 169, at, recurring: 2700, recurringTaxed: true, recurringTotal: 2936, from: at, seats: 1 }
const planned = { from: at, priceId: 'price_2', plan: pro, period: 'month', seats: 1, extraAgents: 1 }

const [tab] = addOn.accountSettingsTabs
const settled = async () => { for (let i = 0; i < 4; i += 1) { await new Promise((r) => { setTimeout(r, 0) }); await nextTick() } }
const says = (status, message) => ({ status, body: message ? { error: { message } } : {} })

describe('the Billing tab', () => {
  let app, page, server, asked, went, kept
  const place = window.location

  // server answers "METHOD /path" with a body, { status, body }, or the next of a
  // list. Asked at Stripe it is as the server has it, unless a test says else.
  const options = Intl.DateTimeFormat.prototype.resolvedOptions
  const inZone = (timeZone) => vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions').mockImplementation(function () { return { ...options.call(this), timeZone } })
  beforeEach(() => {
    inZone('UTC') // not where this runs
    fetchMyInvitations.mockReset().mockResolvedValue([])
    asked = []
    went = ''
    server = { 'GET ': none, 'GET /payment': { amount: 2500, taxed: true }, 'POST /portal': { url: 'https://stripe.example/portal' }, 'POST /checkout': { url: 'https://stripe.example/pay' }, 'POST /quote': quote, 'POST /change': {}, 'POST /change/undo': {} }
    vi.stubGlobal('fetch', vi.fn(async (url, init = {}) => {
      const key = `${init.method} ${url.replace('/api/v1/billing', '')}`
      asked.push(init.body ? [key, JSON.parse(init.body)] : [key])
      let a = server[key] ?? (key === 'POST /refresh' ? server['GET '] : undefined)
      if (Array.isArray(a)) a = a.length > 1 ? a.shift() : a[0]
      if (a instanceof Error) throw a
      const { status, body } = a.body ? a : { status: 200, body: a }
      return { ok: status === 200, status, headers: new Headers(), json: async () => { if (body === 'none') throw new SyntaxError('no JSON'); return structuredClone(body) } }
    }))
    at_('/settings?tab=addon-stripe-billing')
    // jsdom has none.
    Element.prototype.scrollIntoView = vi.fn()
  })
  // jsdom goes nowhere: what is asked for is written down.
  function at_(path) {
    vi.stubGlobal('location', Object.assign(new URL(path, place.origin), { assign: (url) => { went = url } }))
    kept = null
    vi.spyOn(window.history, 'replaceState').mockImplementation((state, _, url) => { kept = state; window.location.search = new URL(url).search })
  }
  afterEach(() => {
    app?.unmount()
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    document.body.innerHTML = ''
  })

  const open = async (billing) => {
    if (billing) server['GET '] = billing
    page = document.createElement('div')
    document.body.append(page)
    app = createApp(tab.component)
    app.mount(page)
    await settled()
  }
  const all = (name) => [...document.querySelectorAll(`[data-test="${name}"]`)]
  const one = (name) => all(name)[0]
  const text = (name) => all(name).map((e) => e.textContent.trim())
  // Somebody whose account has no plan is kept on this page: an invitation to
  // them is said here too.
  it('says who has invited them, with the way to answer', async () => {
    fetchMyInvitations.mockResolvedValue([{ id: 'i1', organizationName: 'Engine Works', invitedByName: 'Ada', role: 'member', expiresAt: at }])
    await open()
    expect(text('waiting-invitations')[0]).toMatch(/You are invited to join an organization\.\s*Engine Works\s*Ada · as a member · until/)
    expect(one('waiting-invitations-answer').getAttribute('to')).toBe('/organization-invitation?list=1')
    app.unmount()
    document.body.innerHTML = ''

    const invited = (n) => ({ id: `i${n}`, organizationName: `Org ${n}`, invitedByName: '', role: 'admin', expiresAt: at })
    fetchMyInvitations.mockResolvedValue([invited(1), invited(2)])
    // A member of a closed organization is refused its billing, not this.
    await open(says(403, 'Only an admin can choose.'))
    expect(text('waiting-invitations')[0]).toMatch(/to join organizations\.\s*Org 1.*Org 2/s)
    expect(one('billing-failed')).toBeDefined()
  })
  it('draws the invitation with the page, not after it', async () => {
    let tell
    fetchMyInvitations.mockReturnValue(new Promise((resolve) => { tell = resolve }))
    await open()
    expect([one('waiting-invitations'), one('billing-take')]).toEqual([undefined, undefined])
    tell([{ id: 'i1', organizationName: 'Engine Works', invitedByName: 'Ada', role: 'member', expiresAt: at }])
    await settled()
    expect([!!one('waiting-invitations'), !!one('billing-take')]).toEqual([true, true])
  })
  const waiting = [{ id: 'i1', organizationName: 'Engine Works', invitedByName: 'Ada', role: 'member', expiresAt: at }]
  it('does not hold the page for an invitation that is long in coming', async () => {
    let tell
    fetchMyInvitations.mockReturnValue(new Promise((resolve) => { tell = resolve }))
    vi.useFakeTimers()
    open()
    await vi.advanceTimersByTimeAsync(1900)
    expect(one('billing-take')).toBeUndefined()
    await vi.advanceTimersByTimeAsync(200)
    expect([!!one('billing-take'), one('waiting-invitations')]).toEqual([true, undefined])
    tell(waiting)
    await vi.advanceTimersByTimeAsync(0)
    expect(one('waiting-invitations')).toBeDefined()
  })
  it('asks for invitations again while the server is away', async () => {
    fetchMyInvitations.mockRejectedValueOnce(new TypeError('offline')).mockResolvedValue(waiting)
    vi.useFakeTimers()
    open()
    await vi.advanceTimersByTimeAsync(5000)
    expect([fetchMyInvitations.mock.calls.length, !!one('waiting-invitations'), !!one('billing-take')]).toEqual([2, true, true])
  })
  it('does not say the server is away where only the invitations are', async () => {
    fetchMyInvitations.mockRejectedValue(new TypeError('offline'))
    vi.useFakeTimers()
    open()
    await vi.advanceTimersByTimeAsync(100)
    expect(page.textContent).toContain('Loading')
    expect(page.textContent).not.toContain('not available')
  })
  it('does nothing more for who left while the invitations were read', async () => {
    fetchMyInvitations.mockReturnValue(new Promise(() => {}))
    vi.useFakeTimers()
    open({ ...none, hasCustomer: true })
    await vi.advanceTimersByTimeAsync(100)
    app.unmount()
    await vi.advanceTimersByTimeAsync(5000)
    expect(asked.map(([k]) => k)).toEqual(['GET '])
  })
  it('says nothing of invitations where there are none to read', async () => {
    await open()
    expect(one('waiting-invitations')).toBeUndefined()
    app.unmount()
    document.body.innerHTML = ''
    fetchMyInvitations.mockRejectedValue(new Error('no such route'))
    await open()
    expect([one('waiting-invitations'), one('billing-failed')]).toEqual([undefined, undefined])
  })
  // They agree to what has to be agreed to before they pay.
  const agree = async () => { for (const box of document.querySelectorAll('input[type="checkbox"]:not(:checked)')) { box.click(); await nextTick() } }
  const click = async (name, i = 0) => {
    if (name === 'billing-take') await agree()
    all(name)[i].click()
    await settled()
  }
  const calls = (key) => asked.filter(([k]) => k === key)
  const type = async (value) => { const f = document.getElementById('billing-extra'); f.value = value; f.dispatchEvent(new Event('input')); await nextTick() }
  const save = async () => { document.getElementById('billing-extra').form.dispatchEvent(new Event('submit', { cancelable: true })); await settled() }
  const yearly = async () => { document.querySelector('input[type="radio"][value="year"]').click(); await settled() }

  it('sits beside the organization, where the server sends people back to', () => {
    expect(tab).toMatchObject({ id: 'billing', label: 'Billing', after: 'profile' })
    expect(addOn.name).toBe('stripe')
  })

  it('has a new organization try the plan, by the month or the year', async () => {
    await open()
    expect(text('billing-offer')[0]).toMatch(/Pro.*For work.*10 active agent connections per user.*Additional agent connections for \$1 a month each.*\$20.*or \$200 per user a year/s)
    expect(text('billing-own-agents')).toEqual(['You connect your own agents, such as Claude Code or Codex; AgentRQ doesn’t include any.'])
    expect(text('billing-take')).toEqual(['Try it for 7 days'])
    expect([one('billing-portal'), one('billing-details')]).toEqual([undefined, undefined])
    await yearly()
    expect(text('billing-offer')[0]).toMatch(/\$200.*2 months off/s)
    await click('billing-take')
    expect(calls('POST /checkout')).toEqual([['POST /checkout', { planId: 2, period: 'year', seats: 1, seatAmount: 20000, agentAmount: 1000, trialDays: 7, planName: 'Pro', agreesToRenew: true, knowsDeleted: false, renewal: renewals.year, ...promises.year, remindersShown: promises.year.reminders }]])
    expect(went).toBe('https://stripe.example/pay')
  })

  it('lets nobody pay who has not agreed, to each plan and period and to these terms', async () => {
    const terms = { url: 'https://a.example/terms', version: 'January 2027' }
    const refunds = 'Payments are not refunded, except where the law gives you that right.'
    await open({ ...none, terms, refunds })
    const boxes = () => [one('billing-agree-terms'), one('billing-agree-renewal')]
    const stands = () => [...boxes().map((b) => b.checked), one('billing-take').disabled]
    const tick = async (box) => { box.click(); await nextTick() }
    expect(stands()).toEqual([false, false, true])
    expect(boxes().map((b) => b.closest('label').textContent.trim())).toEqual(['I agree to the Terms of Service (January 2027). Payments are not refunded, except where the law gives you that right.', renewals.month])
    // What stands of getting money back is beside the box alone.
    expect(one('billing-pays').textContent).not.toContain('Money back')
    expect(boxes()[0].closest('label').querySelector('a')).toMatchObject({ href: terms.url, target: '_blank', rel: 'noopener' })
    for (const [i, blocked] of [[0, true], [1, false], [0, true], [0, false]]) {
      await tick(boxes()[i])
      expect(one('billing-take').disabled).toBe(blocked)
    }
    await yearly()
    expect(stands()).toEqual([false, false, true])
    // The terms are others now: the page shows them, and they are not accepted.
    server['POST /checkout'] = says(409, 'Agree to the terms first.')
    server['GET '] = { ...none, terms: { ...terms, version: 'June 2027' } }
    await agree()
    one('billing-take').click()
    await settled()
    expect(calls('POST /checkout')[0][1]).toMatchObject({ planName: 'Pro', terms, refunds, agreesToRenew: true })
    expect(text('billing-error')).toEqual(['Agree to the terms first.'])
    expect(stands()).toEqual([false, false, true])
  })

  it.each([
    ['price', { offers: [{ ...pro, seatMonth: 2500 }] }], ["agent's price", { offers: [{ ...pro, agentMonth: 200 }] }], ['name', { offers: [{ ...pro, name: 'Plus' }] }],
    ['trial', { trialUsed: true }], ['tax', { addsTax: true }], ['number of people', { people: 2 }],
    // The same total, for others: four at $10 are two at $20.
    ['number of people at the same total', { people: 2, offers: [{ ...pro, seatMonth: 1000 }] }], ['promise', { offers: [{ ...pro, promises: { ...promises, month: { newPrice: '', reminders: 'By email.' } } }] }],
  ])('has them agree anew to another %s', async (_, change) => {
    const terms = { url: 'https://a.example/terms', version: 'January 2027' }
    await open({ ...none, terms })
    server['POST /checkout'] = says(409, 'The plan or its price changed meanwhile.')
    server['GET '] = { ...none, terms, ...change }
    await click('billing-take')
    expect([one('billing-agree-terms').checked, one('billing-agree-renewal').checked, one('billing-take').disabled]).toEqual([false, false, true])
  })

  it('has them agree anew to all when the terms are elsewhere', async () => {
    const terms = { url: 'https://a.example/terms', version: 'January 2027' }
    await open({ ...none, terms })
    server['POST /checkout'] = says(409, 'Agree to the terms first.')
    server['GET '] = { ...none, terms: { ...terms, url: 'https://b.example/terms' } }
    await click('billing-take')
    expect([one('billing-agree-terms').checked, one('billing-agree-renewal').checked, one('billing-take').disabled]).toEqual([false, false, true])
  })

  it('clears the ticks with the number of seats, also when it comes back', async () => {
    await open({ ...none, terms: { url: 'https://a.example/terms', version: 'January 2027' } })
    await agree()
    expect(one('billing-take').disabled).toBe(false)
    await seats('2')
    expect([one('billing-agree-terms').checked, one('billing-agree-renewal').checked, one('billing-take').disabled]).toEqual([false, false, true])
    await agree()
    await seats('1')
    expect([one('billing-agree-terms').checked, one('billing-agree-renewal').checked, one('billing-take').disabled]).toEqual([false, false, true])
  })

  it('shows no old day on a page that was left open overnight', async () => {
    vi.useFakeTimers({ now: new Date(2026, 11, 28, 23, 58), toFake: ['Date', 'setInterval', 'clearInterval'] })
    await open(none)
    await agree()
    const first = () => text('billing-pays')[0].match(/On (.*), if you start today/)[1]
    expect(first()).toBe('January 4, 2027')
    vi.advanceTimersByTime(60000)
    await nextTick()
    expect([first(), one('billing-take').disabled]).toEqual(['January 4, 2027', false])
    vi.advanceTimersByTime(60000)
    await nextTick()
    expect([first(), one('billing-take').disabled]).toEqual(['January 5, 2027', true])
    // A browser that slept has the new one as soon as somebody looks.
    vi.setSystemTime(new Date(2026, 11, 31, 9))
    document.dispatchEvent(new Event('visibilitychange'))
    await nextTick()
    expect(first()).toBe('January 7, 2027')
  })

  it('asks for the renewal alone where there are no terms', async () => {
    await open()
    expect([one('billing-agree-terms'), one('billing-take').disabled]).toEqual([undefined, true])
    await click('billing-agree-renewal')
    expect(one('billing-take').disabled).toBe(false)
  })

  it('says when the data of a cancelled one is deleted', async () => {
    await open({ ...none, status: 'ended', trialUsed: true, endedAt: at, deletesAt: '2027-02-10T12:00:00Z' })
    expect(text('billing-deletes')[0]).toContain('Your data is deleted from February 10, 2027')
    expect(text('billing-take')).toEqual(['Subscribe to Pro'])
  })

  it('has the exports of the teams while it is closed, and there is something to export', async () => {
    const teams = { teams: [{ id: 't1', name: 'Engines' }] }
    const ended = { ...none, status: 'freeEnded', closed: true }
    for (const [b, has] of [[ended, 1], [{ ...ended, closed: false }, 0], [{ ...ended, deletedAt: at }, 0]]) {
      server['GET /api/v1/teams'] = teams
      await open(b)
      expect(all('team-export')).toHaveLength(has)
      app.unmount()
      document.body.innerHTML = ''
    }
    app = null
  })

  it('says why there is no trial where the person had theirs in another organization', async () => {
    const says = () => page.querySelector('[data-test="billing-trial-elsewhere"]')?.textContent
    await open({ ...none, trialUsed: true, trialElsewhere: true })
    expect(says()).toContain('one for each user')
    // Nothing to explain where the organization had its own, or no plan has one.
    for (const b of [{ ...none, trialUsed: true }, { ...none, trialUsed: true, trialElsewhere: true, offers: [studio] }]) {
      app.unmount()
      document.body.innerHTML = ''
      await open(b)
      expect(says()).toBeUndefined()
    }
  })

  it('offers no second trial, and says what went wrong', async () => {
    await open({ ...none, status: 'ended', trialUsed: true, endedAt: at })
    expect([text('billing-take'), one('billing-deletes')]).toEqual([['Subscribe to Pro'], undefined])
    server['POST /checkout'] = says(409, 'This plan is not on sale any more.')
    server['POST /refresh'] = says(424)
    await click('billing-take')
    expect(text('billing-error')).toEqual(['This plan is not on sale any more.'])
    for (const body of ['none', { error: { message: 'internal server error' } }]) {
      server['POST /checkout'] = { status: body === 'none' ? 404 : 500, body }
      await click('billing-take')
      expect(text('billing-error')).toEqual(['That did not work. Try again.'])
    }
    expect(one('billing-take').disabled).toBe(false)
    expect(went).toBe('')
  })

  it('says what everybody costs together, and asks for just that', async () => {
    await open({ ...none, people: 3, trialUsed: true })
    expect(text('billing-offer')[0]).toMatch(/\$20.*per user a month.*\$60 a month for 3 seats.*Due today\$60\.00\.After thatThe same every month, until you cancel\./s)
    server['POST /checkout'] = says(409, 'The plan or its price changed meanwhile. Nothing was charged; look at it again.')
    server['GET '] = { ...none, people: 4, trialUsed: true }
    await click('billing-take')
    expect(calls('POST /checkout')[0][1]).toEqual({ planId: 2, period: 'month', seats: 3, seatAmount: 2000, agentAmount: 100, trialDays: 0, planName: 'Pro', agreesToRenew: true, knowsDeleted: false, renewal: renewals.month, ...promises.month, remindersShown: promises.month.reminders })
    expect(text('billing-error')[0]).toMatch(/changed meanwhile/)
  })

  // The server says the reminders three ways, by where the buyer lives.
  const ways = { newPrice: 'You are told.', reminders: 'By email. In the United Kingdom also every half year.', remindersBritish: 'By email. Also every half year.', remindersElsewhere: 'By email.' }
  const bought = (month) => ({ ...none, offers: [{ ...pro, promises: { ...promises, month } }] })
  it.each([
    ['on a British clock', 'Europe/London', {}, ways.remindersBritish],
    ['on another clock', 'America/New_York', {}, ways.remindersElsewhere],
    ['on a clock of no place', 'UTC', {}, ways.reminders],
    ['on no clock', undefined, {}, ways.reminders],
    ['known to live there, on another clock', 'America/New_York', { british: true, hasCustomer: true }, ways.remindersBritish],
    ['known to live elsewhere, on a British clock', 'Europe/London', { british: false, hasCustomer: true }, ways.remindersElsewhere],
  ])('says the reminders that hold for somebody %s, and sends what was said', async (_, zone, known, said) => {
    inZone(zone)
    await open({ ...bought(ways), ...known })
    expect(text('billing-pays')[0].endsWith(`Reminders${said}`)).toBe(true)
    await agree()
    await click('billing-take')
    expect(calls('POST /checkout')[0][1]).toMatchObject({ newPrice: ways.newPrice, reminders: ways.reminders, remindersShown: said })
  })

  it('says nothing of reminders where none hold, and still takes the order', async () => {
    inZone('Europe/Berlin')
    const only = { newPrice: 'You are told.', reminders: 'In the United Kingdom by email.', remindersBritish: 'By email.', remindersElsewhere: '' }
    await open(bought(only))
    expect(text('billing-pays')[0]).not.toContain('Reminders')
    await agree()
    await click('billing-take')
    expect(calls('POST /checkout')[0][1]).toMatchObject({ reminders: only.reminders, remindersShown: '' })
  })

  const seats = async (value) => { const f = document.getElementById('billing-start-seats'); f.value = value; f.dispatchEvent(new Event('input')); await nextTick() }
  it('has them choose how many seats to start with, and says what that costs', async () => {
    await open({ ...none, people: 2 })
    expect(document.getElementById('billing-start-seats').value).toBe('2')
    await seats('5')
    expect(text('billing-total')).toEqual(['$100 a month for 5 seats'])
    expect(text('billing-offer')[0]).toContain('50 with 5 seats')
    expect(text('billing-pays')[0]).toMatch(/^Due todayNothing\.First paymentOn .*, if you start today: \$100\.00\.After that.*New priceYou are told\.RemindersBy email\.$/)
    // While they type another nothing is wrong yet, and nothing moves.
    await seats('')
    expect([text('billing-total')[0], one('billing-take').disabled]).toEqual(['$100 a month for 5 seats', true])
    expect(text('billing-start-help')[0]).toContain('You are 2 people now')
    await seats('1')
    expect(text('billing-start-help')).toEqual(['Give a whole number from 2 to 1,000.'])
    expect(one('billing-take').disabled).toBe(true)
    await seats('3')
    await click('billing-take')
    expect(calls('POST /checkout')[0][1].seats).toBe(3)
  })
  it('says before paying who of those invited cannot join with so many seats', async () => {
    await open({ ...none, people: 1, invited: 2 })
    expect(text('billing-start-invited')).toEqual(['2 people are invited. With 1 seat they can’t join yet.'])
    await seats('2')
    expect(text('billing-start-invited')).toEqual(['2 people are invited. With 2 seats only 1 of them can join.'])
    await seats('3')
    expect(text('billing-start-invited')).toEqual(['2 people are invited. With 3 seats all of them can join.'])
    app.unmount()
    document.body.innerHTML = ''
    await open({ ...none, people: 1, invited: 0 })
    expect(one('billing-start-invited')).toBeUndefined()
  })
  it('counts who joined meanwhile, and keeps a number that is still enough', async () => {
    await open({ ...none, people: 2 })
    server['POST /checkout'] = says(409, 'The plan or its price changed meanwhile.')
    server['GET '] = { ...none, people: 4 }
    await click('billing-take')
    expect([document.getElementById('billing-start-seats').value, text('billing-total')[0]]).toEqual(['4', '$80 a month for 4 seats'])
    await seats('6')
    server['GET '] = { ...none, people: 5 }
    await click('billing-take')
    expect([document.getElementById('billing-start-seats').value, text('billing-total')[0]]).toEqual(['6', '$120 a month for 6 seats'])
  })
  // Once, and not as a warning: nothing is wrong on the way they came.
  it('says once, calmly, when the trial ends, with the way out beside it', async () => {
    await open({ ...active, status: 'trial' })
    expect(page.textContent).toMatch(/Trial until January 27, 2027 at [\d:]+.[AP]M\. To pay nothing, cancel before then under Manage subscription\./)
    expect(page.textContent.match(/January 27, 2027/g)).toHaveLength(1)
    expect(text('billing-line')[0]).toBe('First payment$25.00 + tax, when the trial ends')
    expect(page.innerHTML).not.toContain('amber')
    expect(text('billing-portal')).toEqual(['Manage subscription'])
    await click('billing-portal')
    expect(went).toBe('https://stripe.example/portal')
  })
  // A checkout that was left has made them known to Stripe, with nothing to manage.
  it.each([
    ['backed out of the checkout', { status: 'none' }, []],
    ['on Free who never paid', { status: 'free', plan: { ...pro, name: 'Free' } }, []],
    ['whose free plan ended', { status: 'freeEnded' }, []],
    ['whose subscription ended', { status: 'ended', billed: true, plan: pro, endedAt: at }, ['Invoices']],
    // An admin's decision moves who paid before to Free: their invoices stay.
    ['who paid and is on Free now', { status: 'free', billed: true, plan: { ...pro, name: 'Free' } }, ['Invoices']],
    ['who paid, and whose free plan ended since', { status: 'freeEnded', billed: true }, ['Invoices']],
  ])('offers no subscription to manage to one %s', async (_, billing, buttons) => {
    await open({ ...none, hasCustomer: true, ...billing })
    expect(text('billing-portal')).toEqual(buttons)
  })
  it('leads to the invoices of a subscription that ended', async () => {
    await open({ ...none, status: 'ended', billed: true, plan: pro, endedAt: at, hasCustomer: true })
    await click('billing-portal')
    expect(went).toBe('https://stripe.example/portal')
  })
  it('manages in Stripe what was made there', async () => {
    await open({ ...active, status: 'none', plan: null, unknownPrice: true })
    expect(text('billing-portal')).toEqual(['Manage subscription'])
  })
  it('asks once for two clicks', async () => {
    await open()
    await agree()
    one('billing-take').click()
    one('billing-take').click()
    await settled()
    expect(calls('POST /checkout')).toHaveLength(1)
  })

  it('says when nothing is on sale', async () => {
    await open({ ...none, offers: [{ ...pro, seatMonth: 0, seatYear: 0 }] })
    expect(one('billing-nothing')).toBeTruthy()
    expect(one('billing-offer')).toBeUndefined()
  })

  it('says what a year saves at each plan where it is not the same', async () => {
    await open({ ...none, offers: [pro, { ...studio, seatYear: 72000 }] })
    expect([...document.querySelectorAll('label:not(:has([type="checkbox"]))')].map((l) => l.textContent.trim())).toEqual(['Monthly', 'Yearly', 'Seats'])
  })

  it('says that a change in a trial costs nothing yet', async () => {
    await open({ ...active, status: 'trial' })
    expect(page.textContent).toContain('A change counts at once, and nothing is paid before the trial is over')
  })

  it('shows a plan that is only sold by the year or the month, with no switch', async () => {
    await open({ ...none, offers: [{ ...pro, seatMonth: 0, agentYear: 0 }] })
    expect(document.querySelectorAll('input[type="radio"]')).toHaveLength(0)
    expect(text('billing-offer')[0]).toContain('$200')
    expect(text('billing-offer')[0]).not.toMatch(/off|Additional agent connections/)
    app.unmount()
    // No more than what it brings is sold.
    await open({ ...none, offers: [{ ...pro, agentsMost: 10 }] })
    expect(text('billing-offer')[0]).not.toContain('Additional agent connections')
    app.unmount()
    await open({ ...none, offers: [{ ...pro, seatYear: 0 }] })
    expect(document.querySelectorAll('input[type="radio"]')).toHaveLength(0)
    expect(text('billing-offer')[0]).not.toContain('a year')
  })

  it.each([['year', '$200'], ['month', '$20'], ['century', '$20']])('starts with the period of a link to it: %s', async (period, price) => {
    at_(`/billing?period=${period}`)
    await open(none)
    expect(text('billing-offer')[0]).toContain(`${price}per user`)
  })

  // Not on the other one, although their plan is all there is for theirs.
  it.each(['month', 'year'])('shows the other plans by the %s they pay by', async (period) => {
    await open({ ...active, period, offers: [pro] })
    expect(document.querySelector('input[type="radio"]:checked').value).toBe(period)
    expect(text('billing-only')[0]).toContain(`sold by the ${period}`)
  })
  it('takes the period of a link over the one they pay by', async () => {
    at_('/billing?period=year')
    await open({ ...active, offers: [pro] })
    expect(document.querySelector('input[type="radio"]:checked').value).toBe('year')
  })

  it('leaves a period that nothing is sold in any more', async () => {
    await open({ ...active, offers: [{ ...pro, seatYear: 0 }] })
    expect(text('billing-only')[0]).toContain('sold by the month')
    app.unmount()
    await open(none)
    await yearly()
    server['POST /checkout'] = says(409, 'This plan is not on sale any more.')
    server['POST /refresh'] = { ...none, offers: [{ ...pro, seatYear: 0 }] }
    await click('billing-take')
    expect(text('billing-offer')[0]).toContain('$20')
  })

  it('says nothing of discounts where there is none, nor a code to enter', async () => {
    await open(none)
    expect([one('billing-pays') !== undefined, page.textContent.includes('discount'), page.textContent.includes('code')]).toEqual([true, false, false])
    app.unmount()
    await open({ ...active, promotionCodes: true })
    expect([text('billing-line')[0], page.textContent.includes('discount')]).toEqual(['Next payment$25.00 + tax on January 27, 2027', false])
  })
  it('says where a code is entered, and that the amounts are without it', async () => {
    await open({ ...none, promotionCodes: true })
    expect(text('billing-before-discounts')).toEqual(['All amounts below are before discounts. You can enter a promotion code on Stripe’s page, which shows what you pay with it.'])
    expect(one('billing-discounted')).toBeUndefined()
  })
  it('says that a discount ends, also once no code can be entered any more', async () => {
    server['GET /payment'] = { amount: 0, taxed: false, discounted: true }
    await open(active)
    expect(text('billing-line')[0]).toBe('Next payment$0.00 on January 27, 2027')
    // Nothing is taxed of nothing, which is not so once it ends.
    expect(text('billing-line')[1]).toContain('1 seat for $20 a month')
    expect(page.textContent).not.toContain(' + tax')
    app.unmount()
    page.remove()
    await open({ ...active, addsTax: true })
    expect(text('billing-line')[1]).toContain('1 seat for $20 a month + tax where it applies')
    expect(text('billing-discounted')).toEqual(['There is a discount on your subscription, and the payment shown is with whatever is left of it by then. Once it ends, you pay the prices shown here.'])
    expect(text('billing-before-discounts')).toEqual(['All amounts below are before discounts.'])
  })

  it('shows what is paid, and leads to the page of Stripe', async () => {
    await open(active)
    expect(text('billing-line')).toEqual(['Next payment$25.00 + tax on January 27, 2027', 'Seats1 of 1 seat taken1 seat for $20 a month + tax', 'Active agent connectionsUp to 1510 included, 5 additional agent connections for $5 a month + tax'])
    expect(text('billing-details')).toEqual(["Payment details and invoices are on Stripe's page."])
    expect(text('billing-portal')).toEqual(['Manage subscription'])
    expect(page.textContent).not.toMatch(/\bcard\b/i)
    await click('billing-portal')
    expect(went).toBe('https://stripe.example/portal')
  })

  it('names the day alone when the amount cannot be read', async () => {
    server['GET /payment'] = says(424, 'Stripe did not answer.')
    await open(active)
    expect(text('billing-line')[0]).toBe('Next paymentOn January 27, 2027')
    expect(one('billing-error')).toBeUndefined()
    app.unmount()
    server['GET /payment'] = { amount: 0, taxed: false }
    await open(active)
    expect(text('billing-line')[0]).toBe('Next paymentOn January 27, 2027')
    app.unmount()
    server['GET /payment'] = { amount: 0, taxed: true }
    await open(active)
    expect(text('billing-line').slice(0, 2)).toEqual(['Next payment$0.00 + tax on January 27, 2027', 'Seats1 of 1 seat taken1 seat for $20 a month + tax'])
  })

  it('does not write an amount beside a plan it is not of', async () => {
    let answer
    const real = fetch.getMockImplementation()
    fetch.mockImplementation((url, init) => (url.endsWith('/payment') && !answer ? new Promise((resolve) => { answer = () => resolve({ ok: true, status: 200, json: async () => ({ amount: 99900, taxed: false }) }) }) : real(url, init)))
    await open({ ...active, next: planned })
    server['GET '] = active
    await click('billing-take-back')
    answer()
    await settled()
    expect(text('billing-line')[0]).toContain('$25.00 + tax')
  })

  it('has a failed payment seen to, and changes nothing until then', async () => {
    server['POST /refresh'] = { ...active, status: 'pastDue' }
    await open({ ...active, status: 'pastDue' })
    expect(text('billing-notice')[0]).toContain('did not go through')
    expect(document.getElementById('billing-extra')).toBeNull()
    expect(one('billing-offer')).toBeUndefined()
    // One button, beside what it is for.
    expect(text('billing-portal')).toEqual(['Manage subscription'])
    expect(page.textContent).not.toMatch(/\bcard\b/i)
    await click('billing-portal')
    expect(went).toBe('https://stripe.example/portal')
  })

  it('asks Stripe before anybody pays what is paid by now', async () => {
    server['POST /refresh'] = active
    await open({ ...active, status: 'pastDue' })
    expect(one('billing-notice')).toBeUndefined()
    app.unmount()
    server['POST /refresh'] = says(424)
    await open({ ...active, pendingUntil: at })
    expect(text('billing-notice')[0]).toContain('waits for its payment')
  })

  it('says at each plan that tax may come on top, before anybody has bought', async () => {
    await open({ ...none, addsTax: true, offers: [pro, studio] })
    expect(text('billing-pays')).toEqual([expect.stringContaining('if you start today: $20.00 + tax where it applies.'), expect.stringContaining('Due today$60.00 + tax where it applies.')])
    expect(page.textContent.match(/tax/g)).toHaveLength(3) // the second has no trial, and says what is paid at least
    app.unmount()
    await open(none)
    expect(page.textContent).not.toContain('tax')
  })

  it.each([[true, 'All prices + tax. '], [false, '']])('goes by what Stripe says of the tax: %j', async (taxed, says) => {
    server['GET /payment'] = { amount: 2500, taxed }
    await open({ ...active, addsTax: true })
    expect(page.textContent).toContain(`${says}You see what it costs before anything changes.`)
    expect(page.textContent.includes('tax')).toBe(taxed)
  })

  it('asks for no amount where nothing is paid next', async () => {
    for (const b of [none, { ...active, endsAt: at }, { ...active, status: 'unpaid' }, { ...active, unknownPrice: true }]) {
      await open(b)
      app.unmount()
    }
    expect(calls('GET /payment')).toEqual([])
  })

  describe('a change', () => {
    it('shows the price of more agents, and charges that', async () => {
      await open(active)
      expect(one('billing-extra-save').disabled).toBe(true)
      await type('7')
      server['GET '] = { ...active, extraAgents: 7 }
      await save()
      expect(text('billing-change')[0]).toContain('you pay $1.55 + tax now')
      expect(text('billing-change-confirm')).toEqual(['Change and pay $1.55 + tax'])
      expect(document.body.textContent).not.toMatch(/1\.69|29\.36/) // no total with the tax
      await click('billing-change-confirm')
      expect(calls('POST /change')).toEqual([['POST /change', { planId: 2, period: 'month', extraAgents: 7, quote }]])
      expect(one('billing-change')).toBeUndefined()
      expect(text('billing-news')).toEqual(['Your plan is changed.'])
      expect(document.getElementById('billing-extra').value).toBe('7')
    })

    it('says that they pay in another currency', async () => {
      server['GET /payment'] = { amount: 2500, taxed: true, currency: 'GBP' }
      await open(active)
      await type('7')
      await save()
      expect(text('billing-change')[0]).toContain('You pay in GBP, each time at the exchange rate of that day.')
    })

    it('is to more seats, or to fewer, but never to fewer than people', async () => {
      await open({ ...active, seats: 5, people: 3 })
      expect(text('billing-line')[1]).toBe('Seats3 of 5 seats taken5 seats for $100 a month + tax')
      const field = document.getElementById('billing-seats')
      const ask = async (value) => { field.value = value; field.dispatchEvent(new Event('input')); await nextTick(); field.form.dispatchEvent(new Event('submit', { cancelable: true })); await settled() }
      await ask('2')
      expect(text('billing-seats-error')).toEqual(['Give a whole number from 3 to 1,000.'])
      await ask('5')
      expect([one('billing-seats-error'), calls('POST /quote').length]).toEqual([undefined, 0])
      server['POST /quote'] = { ...quote, seats: 6 }
      await ask('6')
      expect(calls('POST /quote')[0][1]).toEqual({ planId: 2, period: 'month', extraAgents: 5, seats: 6 })
      expect(document.body.textContent).toContain('Change to 6 seats?')
      expect(text('billing-change')[0]).toContain('Each user has 10 active agent connections of their own, however many seats there are.')
      server['GET '] = { ...active, seats: 6, people: 3 }
      await click('billing-change-confirm')
      expect(field.value).toBe('6')
    })
    it('is not to fewer seats than invitations hold, and says so', async () => {
      await open({ ...active, seats: 4, people: 1, invited: 2 })
      expect(text('billing-line')[1]).toBe('Seats3 of 4 seats taken: 1 person, 2 invited4 seats for $80 a month + tax')
      expect(document.getElementById('billing-seats-help').textContent).toContain('Each user needs one, and each open invitation holds one.')
      const field = document.getElementById('billing-seats')
      const ask = async (value) => { field.value = value; field.dispatchEvent(new Event('input')); await nextTick(); field.form.dispatchEvent(new Event('submit', { cancelable: true })); await settled() }
      await ask('2')
      expect(text('billing-seats-error')).toEqual(['Give a whole number from 3 to 1,000. 2 seats are held by open invitations: take them back under Organization to have fewer.'])
      expect(calls('POST /quote')).toEqual([])
      await ask('3')
      expect(calls('POST /quote')[0][1].seats).toBe(3)
    })
    it('can be to more seats while they are still fewer than people and invitations', async () => {
      await open({ ...active, seats: 1, people: 1, invited: 4 })
      const field = document.getElementById('billing-seats')
      field.value = '3'
      field.dispatchEvent(new Event('input'))
      await nextTick()
      field.form.dispatchEvent(new Event('submit', { cancelable: true }))
      await settled()
      expect(calls('POST /quote')[0][1].seats).toBe(3)
    })
    it('says who is waiting for a seat, and leads to where one is added', async () => {
      await open({ ...active, seats: 1, people: 1, invited: 2 })
      expect(text('billing-waiting')).toEqual(['2 people are invited, and no seat is free: they can’t join yet. 2 more seats are needed.Add seats'])
      const field = document.getElementById('billing-seats')
      field.scrollIntoView = vi.fn()
      await click('billing-add-seats')
      expect(field.scrollIntoView).toHaveBeenCalled()
      expect(document.activeElement).toBe(field)
      app.unmount()
      document.body.innerHTML = ''
      await open({ ...active, seats: 3, people: 1, invited: 2 })
      expect(one('billing-waiting')).toBeUndefined()
    })
    it('says that nobody can join while the seats are not known, and looks again', async () => {
      await open({ ...active, seatsUnknown: true, invited: 1 })
      expect(text('billing-seats-unknown')).toEqual(['How many seats there are is not known right now, so nobody new can join. Whoever is in stays.Look again'])
      expect(one('billing-waiting')).toBeUndefined()
      server['POST /refresh'] = { ...active, seats: 1, people: 1, invited: 1 }
      await click('billing-look-seats')
      expect(one('billing-seats-unknown')).toBeUndefined()
      expect(one('billing-waiting')).toBeDefined()
      app.unmount()
      document.body.innerHTML = ''
      // One way to look again is enough.
      server['POST /refresh'] = { ...active, seatsUnknown: true, changing: true }
      await open({ ...active, seatsUnknown: true, changing: true })
      expect([one('billing-look') !== undefined, one('billing-look-seats')]).toEqual([true, undefined])
    })
    it('says that an order which is not paid yet has people wait', async () => {
      await open({ ...none, invited: 2, ordered: 2 })
      expect(text('billing-ordered')).toEqual(['An order for 2 seats is open on Stripe’s page. Until it is paid or runs out, no more than 2 people can be in.'])
      app.unmount()
      document.body.innerHTML = ''
      await open({ ...none, invited: 2 })
      expect(one('billing-ordered')).toBeUndefined()
    })
    it('has no button to add seats while nothing can be changed', async () => {
      await open({ ...active, seats: 3, people: 1, invited: 2, next: { ...planned, seats: 2 } })
      expect(text('billing-waiting')).toEqual(['2 people are invited, and 1 seat is free: the first to say yes can join. 1 more seat is needed for everybody.'])
      expect(one('billing-take-back')).toBeDefined()
    })
    it('to fewer seats says that nobody is invited to those that go', async () => {
      await open({ ...active, seats: 3, next: { ...planned, seats: 2 } })
      expect(text('billing-next')[0]).toContain('Nobody can be invited to the seats that go.')
      app.unmount()
      document.body.innerHTML = ''
      await open({ ...active, seats: 1, next: planned })
      expect(text('billing-next')[0]).not.toContain('invited')
    })
    it('is only to other seats where the plan sells no agents', async () => {
      await open({ ...active, plan: { ...pro, agentsIncluded: 0, agentMonth: 0, agentYear: 0 }, agentAmount: 0, extraAgents: 0 })
      expect(document.getElementById('billing-extra')).toBe(null)
      expect(document.getElementById('billing-amounts').textContent).toBe('Seats')
      expect(document.getElementById('billing-seats-help').textContent).toBe('Each is $20 a month + tax. Each user needs one.')
    })
    it('keeps all seats with another plan or period', async () => {
      await open({ ...active, seats: 5, people: 3 })
      expect(text('billing-total')[0]).toContain('for 5 seats')
      expect([one('billing-pays'), document.getElementById('billing-start-seats')]).toEqual([undefined, null])
    })
    it('refuses what is no number of agents, before anybody is asked', async () => {
      await open(active)
      for (const wrong of ['', '-1', '1.5', 'ten', '491']) {
        await type(wrong)
        await save()
        expect(text('billing-extra-error')).toEqual(['Give a whole number from 0 to 490.'])
      }
      await type(' 5 ')
      await save()
      expect(one('billing-extra-error')).toBeUndefined()
      expect(calls('POST /quote')).toEqual([])
    })

    it('plans one for less, and takes it back', async () => {
      server['POST /quote'] = { ...quote, atOnce: false, due: 0, dueTaxed: false }
      await open(active)
      await type('0')
      server['GET '] = { ...active, next: planned }
      await save()
      expect(document.querySelector('[role="dialog"] h3').textContent).toBe('Go on without additional agent connections?')
      expect(text('billing-change-confirm')).toEqual(['Change'])
      await click('billing-change-confirm')
      expect(text('billing-news')).toEqual(['Your change is planned.'])
      expect(text('billing-next')[0]).toContain('From January 27, 2027 you have Pro')
      expect(one('billing-offer')).toBeUndefined()
      server['GET '] = active
      await click('billing-take-back')
      expect(calls('POST /change/undo')).toEqual([['POST /change/undo', { from: at, priceId: 'price_2', seats: 1, extraAgents: 1 }]])
      expect(text('billing-news')).toEqual(['Taken back. Everything stays as it is.'])
      expect(one('billing-next')).toBeUndefined()
    })

    it('shows what they have when there is nothing to take back any more', async () => {
      server['POST /change/undo'] = says(409, 'No change is waiting any more.')
      await open({ ...active, next: planned })
      server['POST /refresh'] = { ...active, extraAgents: 1 }
      await click('billing-take-back')
      expect(text('billing-error')).toEqual(['No change is waiting any more.'])
      expect(one('billing-next')).toBeUndefined()
      expect(document.getElementById('billing-extra').value).toBe('1')
    })

    it('lets who has more agents than the plan allows keep them or give up some', async () => {
      await open({ ...active, plan: { ...pro, agentsMost: 12 } })
      await type('6')
      await save()
      expect(text('billing-extra-error')).toEqual(['Give a whole number from 0 to 5.'])
      await type('4')
      await save()
      expect(calls('POST /quote')).toHaveLength(1)
    })

    it('leaves alone what was planned in Stripe', async () => {
      await open({ ...active, next: { from: at, plan: null } })
      expect(text('billing-next')[0]).toContain('set up in Stripe')
      expect(one('billing-take-back')).toBeUndefined()
    })

    it('is to another plan or period, and not to the one they have', async () => {
      await open(active)
      expect(text('billing-take')).toEqual(['Change to Studio'])
      await click('billing-take')
      expect(calls('POST /quote')[0][1]).toEqual({ planId: 3, period: 'month', extraAgents: 0 })
      await click('billing-change-cancel')
      expect(one('billing-change')).toBeUndefined()
      expect(calls('POST /refresh')).toHaveLength(1)
      await yearly()
      expect(text('billing-take')).toEqual(['Pay by the year', 'Change to Studio'])
      await click('billing-take')
      expect(calls('POST /quote')[1][1]).toEqual({ planId: 2, period: 'year', extraAgents: 5 })
    })

    it('begins at the period they pay by, also with nothing else to take there', async () => {
      await open({ ...active, offers: [pro] })
      expect(text('billing-only')[0]).toContain('sold by the month')
      await yearly()
      expect(text('billing-take')).toEqual(['Pay by the year'])
    })

    it('shows the price anew when it is another one by then', async () => {
      server['POST /quote'] = [quote, { ...quote, due: 200 }]
      server['POST /change'] = says(409, 'The price changed meanwhile.')
      await open(active)
      await type('7')
      await save()
      await click('billing-change-confirm')
      expect(text('billing-change-error')).toEqual(['The price changed meanwhile.'])
      expect(text('billing-change-confirm')).toEqual(['Change and pay $2.00 + tax'])
    })

    it('reads the plan again when it cannot be changed any more', async () => {
      server['POST /quote'] = says(409, 'A change is planned already.')
      await open(active)
      await type('7')
      await save()
      expect(text('billing-change-error')).toEqual(['A change is planned already.'])
      expect(one('billing-change-confirm')).toBeUndefined()
      expect(text('billing-change-cancel')).toEqual(['Close'])
      server['POST /refresh'] = { ...active, next: planned }
      await click('billing-change-cancel')
      expect(one('billing-next')).toBeTruthy()
    })

    it('is not sent twice when it may have been made', async () => {
      server['POST /change'] = says(424, 'The change may have been made.')
      await open(active)
      await type('7')
      await save()
      await click('billing-change-confirm')
      expect(text('billing-change-error')).toEqual(['The change may have been made.'])
      expect(one('billing-change-confirm')).toBeUndefined()
      await click('billing-change-cancel')
      expect(calls('POST /refresh')).toHaveLength(2)
    })

    it('is not offered again before it is clear whether it was made', async () => {
      server['POST /change'] = new TypeError('Failed to fetch')
      await open(active)
      await type('7')
      await save()
      server['POST /refresh'] = says(424, 'Stripe did not answer. Nothing changed; try again.')
      await click('billing-change-confirm')
      expect(text('billing-change-error')[0]).toContain('may have been made, and paid')
      await click('billing-change-cancel')
      expect(text('billing-stale')[0]).toContain('may have been made, and paid')
      expect(one('billing-error')).toBeUndefined()
      expect(one('billing-offer')).toBeUndefined()
      expect(document.getElementById('billing-extra')).toBeNull()
      await click('billing-look')
      expect(one('billing-stale')).toBeTruthy()
      server['POST /refresh'] = { ...active, extraAgents: 7 }
      await click('billing-look')
      expect(one('billing-stale')).toBeUndefined()
      expect(document.getElementById('billing-extra').value).toBe('7')
    })

    it('that was refused leaves the page as it is', async () => {
      server['POST /change'] = says(403, 'Only an admin can do this.')
      await open(active)
      await type('7')
      await save()
      server['POST /refresh'] = says(424)
      await click('billing-change-confirm')
      await click('billing-change-cancel')
      expect(text('billing-stale')[0]).toContain('may not be the newest')
      expect(one('billing-offer')).toBeTruthy()
    })

    it('that was made is told so, though it cannot be shown yet', async () => {
      await open(active)
      await type('7')
      await save()
      server['POST /refresh'] = says(424)
      await click('billing-change-confirm')
      expect(text('billing-news')).toEqual(['Your plan is changed.'])
      expect(text('billing-stale')[0]).toContain('may not show here yet')
      expect(one('billing-offer')).toBeUndefined()
    })

    it('reads the plan again though the new price could not be asked for', async () => {
      server['POST /quote'] = [quote, says(424, 'Stripe did not answer.')]
      server['POST /change'] = says(409, 'The last payment did not go through.')
      await open(active)
      await type('7')
      await save()
      await click('billing-change-confirm')
      server['POST /refresh'] = { ...active, status: 'pastDue' }
      await click('billing-change-cancel')
      expect(one('billing-notice')).toBeTruthy()
    })

    it('keeps what is typed while Stripe is asked', async () => {
      let answer
      const real = fetch.getMockImplementation()
      fetch.mockImplementation((url, init) => (url.endsWith('/refresh') ? new Promise((resolve) => { answer = () => resolve(real(url, init)) }) : real(url, init)))
      await open(active)
      await type('8')
      answer()
      await settled()
      expect(document.getElementById('billing-extra').value).toBe('8')
    })

    it('cannot be left while it is made', async () => {
      await open(active)
      await type('7')
      await save()
      one('billing-change-confirm').click()
      one('modal-close').click()
      await nextTick()
      expect(one('billing-change')).toBeTruthy()
      await settled()
      expect(one('billing-change')).toBeUndefined()
    })

    it('leads to Stripe where the payment did not go through, and can be dropped', async () => {
      server['POST /change'] = { payUrl: 'https://stripe.example/invoice' }
      await open(active)
      await type('7')
      await save()
      await click('billing-change-confirm')
      expect(went).toBe('https://stripe.example/invoice')
      app.unmount()
      server['POST /refresh'] = { ...active, pendingUntil: at }
      await open({ ...active, pendingUntil: at })
      expect(text('billing-notice')[0]).toContain('waits for its payment')
      await click('billing-take-back')
      expect(calls('POST /change/undo')).toEqual([['POST /change/undo', { pendingUntil: at }]])
    })

    it('may have been taken back when no clear answer comes, and is looked at again', async () => {
      server['POST /change/undo'] = new TypeError('Failed to fetch')
      await open({ ...active, next: planned })
      server['POST /refresh'] = says(424)
      await click('billing-take-back')
      expect(text('billing-error')[0]).toContain('may have been taken back, or not')
      expect(text('billing-stale')[0]).toContain('may have been taken back, or not')
      server['POST /change/undo'] = says(500, 'internal server error')
      server['POST /refresh'] = active
      await click('billing-take-back')
      expect(text('billing-error')[0]).toContain('may have been taken back, or not')
      expect(one('billing-next')).toBeUndefined()
      expect(one('billing-offer')).toBeTruthy()
    })

    it('is not offered while another is being made, in any window', async () => {
      await open({ ...active, changing: true, next: planned })
      expect(text('billing-stale')[0]).toContain('A change is still being made.')
      expect([one('billing-offer'), document.getElementById('billing-extra'), one('billing-take-back').disabled]).toEqual([undefined, null, true])
      server['GET '] = active
      await click('billing-look')
      expect(one('billing-stale')).toBeUndefined()
      expect(one('billing-offer')).toBeTruthy()
    })

    it('stays unsure until Stripe has answered, also for who went to its page meanwhile', async () => {
      server['POST /change'] = new TypeError('Failed to fetch')
      await open(active)
      await type('7')
      await save()
      server['POST /refresh'] = says(424)
      await click('billing-change-confirm')
      await click('billing-change-cancel')
      await click('billing-portal')
      window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
      await settled()
      expect(text('billing-stale')[0]).toContain('may have been made, and paid')
      expect(one('billing-offer')).toBeUndefined()
    })

    it('is not overwritten by an older answer of Stripe', async () => {
      const older = [], real = fetch.getMockImplementation()
      fetch.mockImplementation((url, init) => (url.endsWith('/refresh') && older.length < 1 ? new Promise((resolve) => { older.push(() => resolve({ ok: true, status: 200, json: async () => active })) }) : real(url, init)))
      await open(active)
      await type('7')
      await save()
      server['POST /refresh'] = { ...active, extraAgents: 7 }
      await click('billing-change-confirm')
      older[0]()
      await settled()
      expect(document.getElementById('billing-extra').value).toBe('7')
    })
  })

  describe('on the way to Stripe', () => {
    it('takes no second click, which would end the page that opens', async () => {
      await open()
      await click('billing-take')
      await click('billing-take')
      expect(calls('POST /checkout')).toHaveLength(1)
      // Back in the page as the browser kept it.
      window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: false }))
      expect(one('billing-take').disabled).toBe(true)
      window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
      await settled()
      expect(one('billing-take').disabled).toBe(false)
      expect(calls('POST /refresh')).toHaveLength(1)
    })

    it('is seen to again when the window is, as in the desktop app, which stays', async () => {
      await open(active)
      window.dispatchEvent(new Event('focus'))
      await settled()
      expect(calls('POST /refresh')).toHaveLength(1)
      await click('billing-portal')
      expect(one('billing-portal').disabled).toBe(true)
      server['POST /refresh'] = { ...active, endsAt: at }
      window.dispatchEvent(new Event('focus'))
      await settled()
      expect(one('billing-portal').disabled).toBe(false)
      expect(page.textContent).toContain('Cancelled. It works until')
      window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
      await settled()
      expect(calls('POST /refresh')).toHaveLength(2)
    })

    it('takes nobody away who went elsewhere meanwhile', async () => {
      await open()
      await agree()
      one('billing-take').click()
      app.unmount()
      await settled()
      expect(calls('POST /checkout')).toHaveLength(1)
      expect(went).toBe('')
    })
  })

  describe('the page of a closed account', () => {
    const [{ path, component, meta }] = addOn.pages
    const shut = { ...none, closed: true }
    const openPage = async (billing) => {
      server['GET '] = billing
      page = document.createElement('div')
      document.body.append(page)
      app = createApp((await component()).default)
      app.mount(page)
      await settled()
    }
    beforeEach(() => { closedAccount.value = null })
    afterEach(() => { closedAccount.value = null })

    it('leaves the way to the data and out open', async () => {
      noteAccount({ message: 'It needs a plan.', pages: [path] })
      await openPage(shut)
      expect([path, meta]).toEqual(['/billing', { resume: true }])
      expect([...one('billing-leave').querySelectorAll('router-link')].map((a) => a.getAttribute('to'))).toEqual(['/settings?tab=profile', '/settings?tab=danger'])
      expect(closedAccount.value).not.toBeNull()
    })

    // They would move when the page above them is drawn.
    it('draws them with the page, not under its loading line', async () => {
      let tell
      fetchMyInvitations.mockReturnValue(new Promise((resolve) => { tell = resolve }))
      await openPage(shut)
      expect(one('billing-leave')).toBeUndefined()
      tell([])
      await settled()
      expect(one('billing-leave')).toBeDefined()
    })

    it('says nothing of that to who can work', async () => {
      await openPage(active)
      expect(one('billing-page')).toBeDefined()
      expect(one('billing-leave')).toBeUndefined()
    })

    it('opens the app again once there is a plan', async () => {
      noteAccount({ message: 'It needs a plan.', pages: [path] })
      at_('/billing?checkout=done')
      server['POST /refresh'] = { ...active, closed: false }
      await openPage(shut)
      expect(one('billing-begin')).toBeDefined()
      expect(one('billing-leave')).toBeUndefined()
      expect(closedAccount.value).toBeNull()
    })
  })

  describe('back from Stripe', () => {
    it('waits for a subscription that was just paid for', async () => {
      at_('/settings?tab=addon-stripe-billing&checkout=done')
      server['POST /refresh'] = [says(424, 'Stripe did not answer.'), none, { ...active, status: 'trial' }]
      vi.useFakeTimers()
      open()
      await vi.advanceTimersByTimeAsync(100)
      expect(text('billing-news')[0]).toContain('confirming your subscription')
      expect(one('billing-offer')).toBeUndefined()
      await vi.advanceTimersByTimeAsync(5000)
      expect(text('billing-news')).toEqual([expect.stringMatching(/^Your trial has begun\.\s*Open your workspaces$/)])
      expect(one('billing-begin').getAttribute('to')).toBe('/')
      expect(calls('POST /refresh')).toHaveLength(3)
      expect(window.location.search).toBe('?tab=addon-stripe-billing')
    })

    it('thanks for one without a trial', async () => {
      at_('/settings?checkout=done')
      server['POST /refresh'] = active
      await open()
      expect(text('billing-news')).toEqual([expect.stringMatching(/^Thank you\. Your subscription has begun\. You can cancel at any time under Manage subscription\.\s*Open your workspaces$/)])
    })

    // They may have paid: what is stored does not say so yet.
    it('keeps the way to Stripe while a payment may not show here', async () => {
      at_('/settings?checkout=done')
      server['POST /refresh'] = { ...none, hasCustomer: true }
      vi.useFakeTimers()
      open({ ...none, hasCustomer: true })
      await vi.advanceTimersByTimeAsync(40000)
      expect(text('billing-portal')).toEqual(['Manage subscription'])
      app.unmount()
      document.body.innerHTML = ''
      vi.useRealTimers()
      at_('/settings')
      server['POST /refresh'] = says(424)
      await open()
      expect(text('billing-portal')).toEqual(['Manage subscription'])
    })

    it('says of a payment that takes days that it is on its way, until it is there', async () => {
      const says = 'Your payment is on its way, which can take a few days. Everything works meanwhile, and you get the receipt by email when it has arrived.'
      at_('/settings?checkout=done')
      server['POST /refresh'] = active
      server['GET /payment'] = { amount: 0, taxed: false, onItsWay: true }
      await open()
      expect(text('billing-news')).toEqual([`Thank you. ${says}Open your workspaces`])
      expect(one('billing-on-its-way')).toBeUndefined()
      app.unmount()
      await open(active)
      expect(text('billing-on-its-way')).toEqual([says])
      app.unmount()
      server['GET /payment'] = { amount: 2000, taxed: false }
      await open(active)
      expect(one('billing-on-its-way')).toBeUndefined()
    })

    it('does not wait for ever, nor for somebody who left', async () => {
      at_('/settings?checkout=done')
      server['POST /refresh'] = none
      vi.useFakeTimers()
      open()
      await vi.advanceTimersByTimeAsync(40000)
      expect(calls('POST /refresh')).toHaveLength(15)
      expect(text('billing-news')[0]).toContain('You need not pay again')
      expect(one('billing-offer')).toBeTruthy()
      app.unmount()
      at_('/settings?checkout=done')
      open()
      await vi.advanceTimersByTimeAsync(3000)
      app.unmount()
      const n = asked.length
      await vi.advanceTimersByTimeAsync(40000)
      expect(asked).toHaveLength(n)
    })

    it('says that nothing was charged, and shows what was done with the card', async () => {
      at_('/settings?checkout=back')
      await open()
      expect(text('billing-news')).toEqual(['Nothing was charged.'])
      expect(Element.prototype.scrollIntoView.mock.contexts).toEqual([one('billing-news')])
      app.unmount()
      // Paid in another window meanwhile, or nobody knows.
      for (const now of [active, says(424)]) {
        at_('/settings?checkout=back')
        server['POST /refresh'] = now
        await open({ ...none, hasCustomer: true })
        expect(one('billing-news')).toBeUndefined()
        app.unmount()
      }
      at_('/settings?checkout=back')
      server['POST /refresh'] = undefined
      await open(active)
      expect(one('billing-news')).toBeUndefined()
      app.unmount()
      at_('/settings?checkout=portal')
      server['POST /refresh'] = { ...active, endsAt: at }
      await open(active)
      expect(page.textContent).toContain('Cancelled. It works until January 27, 2027')
      app.unmount()
      at_('/settings?checkout=portal')
      server['POST /refresh'] = says(424)
      await open(active)
      expect(page.textContent).toContain('Active, paid by the month.')
      expect(text('billing-stale')[0]).toContain('may not be the newest')
      expect(text('billing-take')).toEqual(['Change to Studio'])
      server['POST /refresh'] = { ...active, endsAt: at }
      await click('billing-look')
      expect(one('billing-stale')).toBeUndefined()
      expect(page.textContent).toContain('Cancelled. It works until')
    })

    it('says nothing of this organization to who paid for another', async () => {
      at_('/settings?tab=addon-stripe-billing&checkout=done&organization=8')
      await open(active)
      expect(text('billing-news')).toEqual(['You subscribed for another organization. This page shows the one you work in now.'])
      expect(one('billing-begin')).toBeUndefined()
      expect(window.location.search).toBe('?tab=addon-stripe-billing')
      app.unmount()
      at_('/settings?checkout=back&organization=8')
      await open(none)
      expect(one('billing-news')).toBeUndefined()
      app.unmount()
      at_('/settings?checkout=done&organization=7')
      await open(active)
      expect(text('billing-news')[0]).toContain('Your subscription has begun.')
    })

    it('says so to who comes from an email about another organization', async () => {
      at_('/settings?tab=addon-stripe-billing&organization=8')
      await open(active)
      expect(text('billing-news')).toEqual(['This page shows the organization you work in now. Your email was about another one: nothing here changes that one.'])
      expect(window.location.search).toBe('?tab=addon-stripe-billing')
      app.unmount()
      at_('/settings?tab=addon-stripe-billing&organization=7')
      await open(active)
      expect(one('billing-news')).toBeUndefined()
      expect(window.location.search).toBe('?tab=addon-stripe-billing')
    })

    it('says so where they cannot see the plan, too', async () => {
      const no = says(403, 'Only an admin of the organization can see and change its plan.')
      at_('/settings?tab=addon-stripe-billing&organization=8')
      await open(no)
      expect(text('billing-from')).toEqual(['You were sent here for one of your organizations, which may be another one than you work in now.'])
      app.unmount()
      at_('/settings?tab=addon-stripe-billing')
      await open(no)
      expect(one('billing-from')).toBeUndefined()
    })

    it('is not said again when they go back in the browser', async () => {
      at_('/settings?tab=addon-stripe-billing&checkout=back')
      await open()
      expect(kept.current).toBe('/settings?tab=addon-stripe-billing')
    })

    it('still asks for what was paid when the page came only at the second try', async () => {
      at_('/settings?checkout=done')
      server['GET '] = [says(500), none]
      server['POST /refresh'] = active
      await open()
      await click('billing-retry')
      expect(text('billing-news')).toEqual([expect.stringMatching(/^Thank you\. Your subscription has begun\. You can cancel at any time under Manage subscription\.\s*Open your workspaces$/)])
    })
  })

  describe('that cannot be read', () => {
    it('tries again when asked to', async () => {
      await open({ status: 500, body: 'none' })
      expect(text('billing-failed')[0]).toContain('could not be loaded')
      server['GET '] = none
      await click('billing-retry')
      expect(one('billing-offer')).toBeTruthy()
    })
    it('says to whoever is no admin that they are none', async () => {
      await open(says(403, 'Only an admin of the organization can see and change its plan.'))
      expect(text('billing-failed')).toEqual(['Only an admin of the organization can see and change its plan.'])
      expect(one('billing-retry')).toBeUndefined()
    })
    it('waits while the server is away', async () => {
      server['GET '] = [says(503), none]
      vi.useFakeTimers()
      open()
      await vi.advanceTimersByTimeAsync(10)
      expect(page.textContent).toContain('The server is not available right now')
      await vi.advanceTimersByTimeAsync(60000)
      expect(one('billing-offer')).toBeTruthy()
    })
  })
})
