// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The admins' list of those without a subscription, and an email to one of them. */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import { SERVER_AWAY } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { adminSays, recently } from '../followUp'
import addOn from '../index.js'

const LIST = '/admin/v1/addons/stripe/follow-up'
const ADA = {
  id: 'a1', organization: 'Acme', name: 'Ada', email: 'ada@example.com', since: '2027-01-02T09:30:00Z', reasons: [{ reason: 'payment', since: '2027-01-02T09:30:00Z' }],
  standing: '', trialEndsAt: null, note: '', contactedAt: null, contactedBy: '', done: false, doneAt: null, doneBy: '', unsubscribed: false, revision: 3,
}
const BOB = {
  ...ADA, id: 'b2', organization: 'Bobs', name: '', email: 'bob@example.com', note: 'called <b>twice</b>', revision: 1, done: true, doneAt: '2027-01-02T10:00:00Z', doneBy: 'gone', contactedAt: '2027-01-01T10:00:00Z', contactedBy: 'x1',
  trialEndsAt: '2027-01-04T09:30:00Z', reasons: [{ reason: 'trialEnds', since: '2027-01-01T09:30:00Z' }, { reason: 'trialIdle', since: '2026-12-20T09:30:00Z' }],
}
// As a search finds them: a subscriber, and somebody in others' organizations alone.
const CY = { ...ADA, id: 'c3', organization: 'Cyan', name: 'Cy', email: 'cy@example.com', reasons: [], standing: 'subscribed' }
const DEE = { ...ADA, id: 'd4', organization: '', name: 'Dee', email: 'Dee@example.com', reasons: [], standing: 'person' }
const LETTER = { bcc: 'copy@example.com', organization: 'Acme', name: 'Ada', email: 'ada@example.com', subject: 'Did something go wrong?', body: 'Hi,\n\nhello.', contactedAt: null, contactedBy: '', unsubscribed: false }
const { toasts } = useToasts()
const settled = async () => { for (let i = 0; i < 8; i++) await new Promise((r) => setTimeout(r, 0)) }
const json = (body, status = 200) => new Response(JSON.stringify(body), { status })
const refusal = (status, message, field) => () => json({ error: { message, code: status }, field }, status)
const ended = () => json({}, 401)

// over answers a request, by its method and path, in place of the server.
let app, page, router, server, letter, admins, calls, over, hits, noCopy

function serve(url, init) {
  const method = init?.method ?? 'GET', body = init?.body && JSON.parse(init.body)
  const path = url.replace(LIST, '')
  calls.push([`${method} ${path}`, ...(body ? [body] : [])])
  const other = over[`${method} ${path}`]
  if (other) return other()
  if (url === '/admin/v1/admins') return admins ? json({ admins }) : json({}, 404)
  if (url.endsWith('/limits/defaults')) return json({}, 404)
  if (!url.startsWith(LIST)) return json({ plans: [], undecided: 0, followUp: true })
  if (path.endsWith('/letter/preview')) return json({ html: '<p>As it looks</p>' })
  if (path === '/search') return json(hits)
  if (path === '/unsubscribe') return json({ unsubscribed: true })
  const lead = [...server.organizations, CY, DEE].find((l) => path.startsWith(`/${l.id}`))
  if (/\/letter(\?found=1)?$/.test(path) && method === 'GET') return json(letter)
  if (path.endsWith('/letter')) return json({ ...lead, noCopy, contactedAt: '2027-01-02T12:00:00Z', contactedBy: 'x1', revision: lead.revision + 1 })
  if (method === 'PUT') return json({ ...lead, ...body, ...(body.done && { doneAt: '2027-01-02T12:00:00Z', doneBy: 'x1' }), ...(body.contacted && { contactedAt: '2027-01-02T12:00:00Z', contactedBy: 'x1' }), revision: lead.revision + 1 })
  return json(server)
}

beforeEach(() => {
  server = {
    organizations: [ADA, BOB], count: 2, page: 1, pageSize: 50, free: 0, freeName: 'Early', lacks: '',
    reasons: [{ reason: 'payment', count: 1 }, { reason: 'noPlan', count: 0 }, { reason: 'trialEnds', count: 1 }, { reason: 'trialIdle', count: 1 }],
  }
  letter = LETTER
  admins = [{ id: 'x1', email: 'eve@example.com' }]
  calls = []
  over = {}
  hits = { organizations: [ADA, CY, DEE], more: false, missing: [], addresses: [] }
  noCopy = []
  toasts.value = []
  vi.stubGlobal('fetch', vi.fn(async (url, init) => serve(url, init)))
})
afterEach(() => {
  app.unmount()
  page.remove()
  vi.unstubAllGlobals()
})

async function open(query = '?followUp=1') {
  const { default: component } = await addOn.adminPage.component()
  router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/admin/stripe', component }, { path: '/:rest(.*)', component: { render: () => h('p', 'elsewhere') } }],
  })
  await router.push(`/admin/stripe${query}`)
  page = document.createElement('div')
  document.body.append(page)
  app = createApp({ render: () => h(RouterView) })
  app.use(router)
  app.mount(page)
  await settled()
}
const all = (name) => [...document.querySelectorAll(`[data-test="${name}"]`)]
const one = (name) => all(name)[0]
const click = async (name, i = 0) => { all(name)[i].click(); await settled() }
const type = async (name, value) => {
  one(name).value = value
  one(name).dispatchEvent(new Event('input'))
  await nextTick()
}
const text = (name, i = 0) => all(name)[i]?.textContent.replace(/\s+/g, ' ').trim()
const sent = (start) => calls.filter(([c]) => c.startsWith(start))
const at = () => router.currentRoute.value.fullPath
const view = async (label) => {
  const el = [...one('letter').querySelectorAll('[role="radiogroup"] label')].find((l) => l.textContent.trim() === label)
  el.querySelector('input').click()
  await settled()
}
const search = async (what) => { await type('leads-search-field', what); await click('leads-search-button') }
const confirm = async () => { [...document.querySelectorAll('[role="dialog"] button')].find((b) => b.textContent.trim() === 'Unsubscribe').click(); await settled() }
const submitNote = async () => { one('lead-note-form').dispatchEvent(new Event('submit', { cancelable: true })); await settled() }

describe('the list', () => {
  it('opens from the plans, where it is on', async () => {
    await open('')
    await click('plans-follow-up')
    expect([at(), page.querySelector('h1').textContent, all('lead-row').length, one('plan-new')]).toEqual(['/admin/stripe?followUp=1', 'Plans/Follow up', 2, undefined])
    await click('plans-back')
    expect([at(), one('leads')]).toEqual(['/admin/stripe', undefined])
  })

  it('shows the plans where it is off', async () => {
    over['GET /admin/v1/addons/stripe/plans'] = () => json({ plans: [], undecided: 0 })
    await open()
    expect([one('leads'), one('plans-follow-up'), !!one('plans-list')]).toEqual([undefined, undefined, true])
  })

  it('says why somebody is there, and what was done', async () => {
    server.free = 7
    await open()
    expect(all('lead-reason').map((r) => r.textContent.replace(/\s+/g, ' '))).toEqual([
      expect.stringMatching(/^Opened the payment page, not finished, since Jan 2, 2027/), expect.stringMatching(/^Trial ends Jan 4, 2027/), expect.stringMatching(/^In the trial, no agent ever connected, since Dec 20, 2026/),
    ])
    expect(text('lead-row')).toContain('Ada · ada@example.com')
    expect(text('lead-contacted')).toMatch(/^Contacted Jan 1, 2027.* by eve@example.com$/)
    expect(text('lead-done')).toMatch(/^Done Jan 2, 2027.* by the superadmin$/)
    // A note is plain text.
    expect([text('lead-note'), one('lead-note').querySelector('b')]).toEqual(['called <b>twice</b>', null])
    expect(text('leads-free')).toBe('7 organizations on Early are not in this list until it ends for them.')
    expect(one('leads-page')).toBeUndefined()
  })

  it('says when alone while the admins are not known', async () => {
    over['GET /admin/v1/admins'] = refusal(500)
    server.free = 1
    await open()
    expect(text('lead-contacted')).not.toContain(' by ')
    expect(text('leads-free')).toContain('1 organization on Early is not')
  })

  it('filters by the reason, and turns pages', async () => {
    Object.assign(server, { count: 120, page: 1 })
    await open()
    expect(text('leads-page')).toBe('Page 1 of 3')
    expect([...one('leads-reason').options].map((o) => o.text)).toEqual(['All reasons', 'Opened the payment page, not finished (1)', 'Signed up, no plan (0)', 'Trial ends within 3 days (1)', 'In the trial, no agent ever connected (1)'])
    server.page = 2
    await click('leads-older')
    expect(at()).toBe('/admin/stripe?followUp=1&page=2')
    server.page = 1
    await click('leads-newer')
    expect(at()).toBe('/admin/stripe?followUp=1&page=1')
    Object.assign(server, { organizations: [], count: 0 })
    one('leads-reason').value = 'noPlan'
    one('leads-reason').dispatchEvent(new Event('change'))
    await settled()
    expect([at(), text('leads-none')]).toEqual(['/admin/stripe?followUp=1&reason=noPlan', 'Nobody to follow up on for this reason.'])
    expect(sent('GET ?').map(([c]) => c)).toEqual(['GET ?reason=&page=1', 'GET ?reason=&page=2', 'GET ?reason=&page=1', 'GET ?reason=noPlan&page=1'])
    // What is no reason is none.
    await router.push('/admin/stripe?followUp=1&reason=toString')
    await settled()
    expect(text('leads-none')).toBe('Nobody to follow up on.')
  })

  it('keeps the reason from page to page, and leaves for the plans', async () => {
    Object.assign(server, { count: 120 })
    await open('?followUp=1&reason=payment')
    await click('leads-older')
    expect(at()).toBe('/admin/stripe?followUp=1&reason=payment&page=2')
    await click('plans-back')
    expect([at(), !!one('plans-list'), sent('GET ?').length]).toEqual(['/admin/stripe', true, 2])
  })

  it('waits for a server that is away', async () => {
    over['GET ?reason=&page=1'] = () => { throw new TypeError('Failed to fetch') }
    await open()
    expect(page.textContent).toContain(SERVER_AWAY)
  })

  it('shows the answer that was asked for last', async () => {
    await open()
    let late, broken
    over['GET ?reason=payment&page=1'] = () => new Promise((r) => { late = r })
    over['GET ?reason=trialEnds&page=1'] = () => new Promise((_, r) => { broken = r })
    await router.push('/admin/stripe?followUp=1&reason=payment')
    await router.push('/admin/stripe?followUp=1&reason=trialEnds')
    await router.push('/admin/stripe?followUp=1&reason=trialIdle')
    await settled()
    late(json({ ...server, organizations: [], count: 0 }))
    broken(Object.assign(new Error('no'), { status: 400 }))
    await settled()
    expect([all('lead-row').length, one('leads-error')]).toEqual([2, undefined])
  })

  it('can be tried again, and keeps the old one when a reading fails', async () => {
    over['GET ?reason=&page=1'] = refusal(400, 'No list today.')
    await open()
    expect(text('leads-failed')).toContain('No list today.')
    over = {}
    await click('leads-retry')
    expect(all('lead-row').length).toBe(2)
    over['GET ?reason=payment&page=1'] = refusal(400, 'Not now.')
    await router.push('/admin/stripe?followUp=1&reason=payment')
    await settled()
    expect([text('leads-error'), all('lead-row').length]).toEqual(['Not now.', 2])
  })
})

describe('what is written down', () => {
  it('has a note, with the revision that was seen', async () => {
    await open()
    await click('lead-note-button')
    expect([document.activeElement, one('lead-note-save').disabled]).toEqual([one('lead-note-field'), true])
    expect(one('lead-note-field').placeholder).toBe('The person can see this in their export')
    await type('lead-note-field', 'Call on Monday')
    await submitNote()
    expect(sent('PUT')).toEqual([['PUT /a1', { note: 'Call on Monday', revision: 3 }]])
    expect([text('lead-note'), one('lead-note-form')]).toEqual(['Call on Monday', undefined])
  })

  it('can be closed without a change', async () => {
    await open()
    await click('lead-note-button', 1)
    expect(one('lead-note-field').value).toBe('called <b>twice</b>')
    await click('lead-note-button', 1)
    expect(one('lead-note-form')).toBeUndefined()
    await click('lead-note-button')
    ;[...one('lead-note-form').querySelectorAll('button')].find((b) => b.textContent === 'Cancel').click()
    await settled()
    expect([one('lead-note-form'), sent('PUT')]).toEqual([undefined, []])
  })

  it('is done, or not, or contacted elsewhere', async () => {
    await open()
    await click('lead-done-button')
    expect([sent('PUT')[0], text('lead-done-button'), all('lead-done').length]).toEqual([['PUT /a1', { done: true, revision: 3 }], 'Not done', 2])
    await click('lead-done-button', 1)
    expect([sent('PUT')[1], text('lead-done-button', 1)]).toEqual([['PUT /b2', { done: false, revision: 1 }], 'Done'])
    await click('lead-note-button')
    await click('lead-contacted-button')
    expect([sent('PUT')[2], text('lead-contacted'), one('lead-note-form')]).toEqual([['PUT /a1', { contacted: true, revision: 4 }], expect.stringContaining('by eve@example.com'), undefined])
  })

  it('keeps a note that was typed when they were contacted elsewhere', async () => {
    await open()
    await click('lead-note-button')
    await type('lead-note-field', 'Called her')
    await click('lead-contacted-button')
    expect([sent('PUT'), text('lead-note')]).toEqual([[['PUT /a1', { contacted: true, note: 'Called her', revision: 3 }]], 'Called her'])
  })

  it('reads the list again when another admin was first, and keeps what was typed', async () => {
    await open()
    await click('lead-note-button')
    await type('lead-note-field', 'Mine')
    over['PUT /a1'] = refusal(409, 'Another admin changed this.')
    server.organizations = [{ ...ADA, note: 'Theirs', revision: 4 }, BOB]
    await submitNote()
    expect([toasts.value[0].message, one('lead-note-field').value, sent('GET ?').length]).toEqual(['Another admin changed this.', 'Mine', 2])
    over['PUT /a1'] = () => { throw new TypeError('Failed to fetch') }
    await submitNote()
    expect([toasts.value.at(-1).message, sent('GET ?').length]).toEqual(['The server could not confirm it. Reload to see what is stored.', 2])
  })
})

describe('an email', () => {
  it('is sent by one click, as it was changed', async () => {
    await open()
    expect(all('lead-write').map((b) => b.getAttribute('aria-label'))).toEqual(['Write to Ada', 'Write to bob@example.com'])
    await click('lead-write')
    expect([text('letter-to'), one('letter-subject').value, one('letter-again'), one('letter-last')]).toEqual(['To ada@example.com, about Acme.', LETTER.subject, undefined, undefined])
    await type('letter-subject', 'Hello')
    await type('letter-body', 'Hi Ada')
    await view('Preview')
    expect([sent('POST'), one('letter-preview').getAttribute('srcdoc'), one('letter-preview').getAttribute('sandbox')]).toEqual([[['POST /a1/letter/preview', { subject: 'Hello', body: 'Hi Ada', bcc: 'copy@example.com' }]], '<p>As it looks</p>', ''])
    await view('Text')
    expect(one('letter-body').value).toBe('Hi Ada')
    await click('letter-send')
    expect(sent('POST').at(-1)).toEqual(['POST /a1/letter', { subject: 'Hello', body: 'Hi Ada', bcc: 'copy@example.com', contactedAt: null }])
    expect([one('letter'), toasts.value[0].message, text('lead-contacted')]).toEqual([undefined, 'Email sent to ada@example.com.', expect.stringContaining('by eve@example.com')])
    // The next one begins anew.
    await click('lead-write')
    expect(one('letter-subject').value).toBe(LETTER.subject)
  })

  it('keeps what was typed when it is closed, and needs a subject and a text', async () => {
    await open()
    await click('lead-write', 1)
    expect(one('letter').textContent).toContain('Write to bob@example.com')
    await click('letter-cancel')
    await click('lead-write')
    await type('letter-body', ' ')
    expect(one('letter-send').disabled).toBe(true)
    await type('letter-body', 'Half a thought')
    await click('letter-cancel')
    expect(one('letter')).toBeUndefined()
    await click('lead-write')
    expect(one('letter-body').value).toBe('Half a thought')
  })

  it('warns of somebody who was contacted in the last 14 days', async () => {
    letter = { ...LETTER, contactedAt: new Date(Date.now() - 3600000).toISOString(), contactedBy: 'x1' }
    await open()
    await click('lead-write')
    expect(text('letter-again')).toMatch(/^They were contacted .* by eve@example.com, less than 14 days ago\.$/)
    await click('letter-cancel')
    letter = { ...LETTER, contactedAt: '2020-01-01T00:00:00Z', contactedBy: 'x1' }
    await click('lead-write')
    expect([one('letter-again'), text('letter-last')]).toEqual([undefined, expect.stringContaining('Last contacted Jan 1, 2020')])
  })

  it('is not written to whoever unsubscribed, nor while something lacks', async () => {
    server.organizations = [{ ...ADA, unsubscribed: true }, { ...BOB, email: '' }]
    await open()
    expect([text('lead-unsubscribed'), all('lead-write').map((b) => b.disabled)]).toEqual(['Unsubscribed', [true, true]])
    app.unmount()
    page.remove()
    Object.assign(server, { organizations: [{ ...ADA, name: '', email: '' }, BOB], lacks: 'Nobody can be written to yet.' })
    await open()
    expect([text('leads-lacks'), all('lead-write').map((b) => b.disabled), one('lead-write').getAttribute('aria-label')]).toEqual(['Nobody can be written to yet.', [true, true], 'Write to Acme'])
  })

  it('says that somebody was first, and asks anew', async () => {
    await open()
    await click('lead-write')
    await type('letter-body', 'Mine')
    over['POST /a1/letter'] = refusal(409, 'Somebody has written to this person.')
    letter = { ...LETTER, contactedAt: new Date().toISOString(), contactedBy: 'x1' }
    await click('letter-send')
    expect([text('letter-error'), !!one('letter-again'), one('letter-body').value, sent('GET ?').length]).toEqual(['Somebody has written to this person.', true, 'Mine', 2])
    letter = { ...LETTER, unsubscribed: true }
    await click('letter-send')
    expect([text('letter-unsubscribed'), one('letter-send'), text('letter-cancel')]).toEqual(['ada@example.com unsubscribed from these emails, and cannot be written to from here.', undefined, 'Close'])
  })

  it('stays as it is when it cannot be asked anew', async () => {
    await open()
    await click('lead-write')
    over['POST /a1/letter'] = refusal(404, 'Not on the list any more.')
    over['GET /a1/letter'] = refusal(404, 'Not on the list any more.')
    await click('letter-send')
    expect([text('letter-error'), !!one('letter-body')]).toEqual(['Not on the list any more.', true])
  })

  it('shows what is wrong at its field, and any other error below', async () => {
    await open()
    await click('lead-write')
    over['POST /a1/letter/preview'] = refusal(400, 'The subject has to be one line.', 'subject')
    await view('Preview')
    expect([one('letter-subject').getAttribute('aria-invalid'), text('letter')]).toEqual(['true', expect.stringContaining('The subject has to be one line.')])
    over['POST /a1/letter'] = refusal(424, 'The mail server did not take the email.')
    await click('letter-send')
    expect([one('letter-subject').getAttribute('aria-invalid'), text('letter-error')]).toEqual(['false', 'The mail server did not take the email.'])
  })

  it('cannot be closed while it goes out', async () => {
    await open()
    await click('lead-write')
    let answer
    over['POST /a1/letter'] = () => new Promise((r) => { answer = r })
    await click('letter-send')
    expect([text('letter-send'), one('letter-send').disabled]).toEqual(['Sending…', true])
    one('letter').querySelector('[data-test="modal-close"]').click()
    await settled()
    expect(one('letter')).toBeDefined()
    answer(json(ADA))
    await settled()
    expect(one('letter')).toBeUndefined()
  })

  it('can be opened again after an error', async () => {
    over['GET /a1/letter'] = refusal(500)
    await open()
    await click('lead-write')
    expect([text('letter-error'), one('letter-send')]).toEqual(['The email could not be opened. Try again.', undefined])
    over = {}
    await click('letter-retry')
    expect(one('letter-subject').value).toBe(LETTER.subject)
  })
})

describe('a copy', () => {
  it('goes to others for this email alone, and its address is checked', async () => {
    await open()
    await click('lead-write')
    await type('letter-bcc', 'nobody')
    over['POST /a1/letter'] = refusal(400, 'Write email addresses alone.', 'bcc')
    await click('letter-send')
    expect([one('letter-bcc').getAttribute('aria-invalid'), text('letter')]).toEqual(['true', expect.stringContaining('Write email addresses alone.')])
    over = {}
    await type('letter-bcc', '')
    await click('letter-send')
    expect([sent('POST').at(-1)[1].bcc, toasts.value.length]).toEqual(['', 1])
  })

  it('that did not go is said, and that the email did', async () => {
    noCopy = ['copy@example.com', 'two@example.com']
    await open()
    await click('lead-write')
    await click('letter-send')
    expect(toasts.value.map((t) => t.message)).toEqual(['Email sent to ada@example.com.', 'The copy to copy@example.com and two@example.com may not have arrived. ada@example.com has the email: do not send it again.'])
  })
})

describe('the search', () => {
  it('finds whoever is on the list or not, and says so', async () => {
    Object.assign(server, { free: 3, count: 120 })
    hits = { ...hits, missing: ['0000000001A'], addresses: [{ email: 'new@example.com', unsubscribed: false }] }
    await open()
    await search(' ada@example.com\n0000000001A ')
    expect(sent('POST')).toEqual([['POST /search', { text: 'ada@example.com\n0000000001A' }]])
    expect([text('leads-found'), text('leads-missing'), text('leads-address')]).toEqual(['3 found.', 'Nobody has the id 0000000001A.', 'No account here has new@example.com.Unsubscribe'])
    expect(all('lead-standing').map((p) => p.textContent)).toEqual(['Not on the list: has a subscription', 'Not on the list: founded no organization'])
    expect(all('lead-row').map((r) => r.querySelector('h2').textContent)).toEqual(['Acme', 'Cyan', 'Dee'])
    // Nothing of the list, nor a button that means nothing for one.
    expect([one('leads-reason'), one('leads-page'), one('leads-free'), all('lead-done-button').length, all('lead-note-button').length]).toEqual([undefined, undefined, undefined, 1, 2])
    // What was typed is in no address.
    expect(at()).toBe('/admin/stripe?followUp=1')
    await click('leads-search-clear')
    expect([all('lead-row').length, one('leads-search-field').value, !!one('leads-reason')]).toEqual([2, '', true])
  })

  it('goes by Enter, once at a time, and for nothing not at all', async () => {
    await open()
    const enter = async () => { one('leads-search-field').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', cancelable: true })); await nextTick() }
    await enter()
    expect([sent('POST'), one('leads-search-button').disabled]).toEqual([[], true])
    let answer
    over['POST /search'] = () => new Promise((r) => { answer = r })
    await type('leads-search-field', 'ada')
    await enter()
    await enter()
    expect([sent('POST').length, text('leads-search-button')]).toEqual([1, 'Searching…'])
    answer(json({ ...hits, organizations: [], missing: ['a', 'b'] }))
    await settled()
    expect([text('leads-found'), text('leads-missing'), one('leads-none')]).toEqual(['Nobody found.', 'Nobody has the ids a, b.', undefined])
  })

  it('says that there are more, and what is wrong', async () => {
    hits.more = true
    await open()
    await search('a')
    expect(text('leads-found')).toBe('The first 3 found. Search for more of the name to see the others.')
    over['POST /search'] = refusal(400, 'That is too many at once.', 'search')
    await click('leads-search-button')
    expect([text('leads-search'), one('leads-search-field').getAttribute('aria-invalid')]).toEqual([expect.stringContaining('That is too many at once.'), 'true'])
  })

  it('writes to one who is on no list as such, and about them', async () => {
    letter = { ...LETTER, organization: '', subject: '', body: 'Hi {{name}},\n\n', email: 'Dee@example.com' }
    hits.organizations = [ADA, CY, DEE, { ...DEE, id: 'e5', name: '' }]
    await open()
    await search('dee')
    expect(all('lead-row')[3].querySelector('h2').textContent).toBe('Dee@example.com')
    await click('lead-write', 2)
    expect([sent('GET /d4'), text('letter-to'), one('letter-send').disabled]).toEqual([[['GET /d4/letter?found=1']], 'To Dee@example.com.', true])
    await type('letter-subject', 'Hello')
    await view('Preview')
    expect(sent('POST').at(-1)[1].found).toBe(true)
    await click('letter-send')
    expect([sent('POST').at(-1)[1].found, all('lead-contacted').length]).toEqual([true, 1])
    await click('lead-note-button', 1)
    await type('lead-note-field', 'x')
    over['PUT /c3'] = refusal(409, 'Another admin changed this.')
    await submitNote()
    expect([sent('PUT'), sent('POST /search').length]).toEqual([[['PUT /c3', { note: 'x', revision: 3, found: true }]], 2])
    expect(one('lead-note-field').value).toBe('x')
    // Whatever is in the field by now, those who are shown are read anew.
    await type('leads-search-field', '')
    await submitNote()
    expect(sent('POST /search').map(([, body]) => body.text)).toEqual(['dee', 'dee', 'dee'])
  })
})

describe('unsubscribing somebody', () => {
  it('asks first, and holds for all that is theirs', async () => {
    hits.organizations = [ADA, { ...CY, email: 'ADA@example.com' }]
    await open()
    await search('ada')
    await click('lead-off')
    expect(document.querySelector('[role="dialog"]').textContent).toContain('ada@example.com gets no more emails from your team')
    ;[...document.querySelectorAll('[role="dialog"] button')].find((b) => b.textContent.trim() === 'Cancel').click()
    await settled()
    expect(sent('POST /unsubscribe')).toEqual([])
    await click('lead-off')
    await confirm()
    expect([sent('POST /unsubscribe'), all('lead-unsubscribed').length, all('lead-off').length, toasts.value[0].message]).toEqual([[['POST /unsubscribe', { id: 'a1' }]], 2, 0, 'ada@example.com is unsubscribed.'])
    await click('leads-search-clear')
    expect([all('lead-unsubscribed').length, all('lead-off').length]).toEqual([1, 1])
  })

  it('works from the list too', async () => {
    await open()
    await click('lead-off', 1)
    await confirm()
    expect([sent('POST /unsubscribe'), all('lead-unsubscribed').length]).toEqual([[['POST /unsubscribe', { id: 'b2' }]], 1])
  })

  it('works for an address that no account has', async () => {
    hits = { organizations: [], more: false, missing: [], addresses: [{ email: 'new@example.com', unsubscribed: false }] }
    await open()
    await search('new@example.com')
    await click('leads-address-off')
    await confirm()
    expect([sent('POST /unsubscribe'), text('leads-address'), one('leads-address-off')]).toEqual([[['POST /unsubscribe', { email: 'new@example.com' }]], 'No account here has new@example.com. Unsubscribed', undefined])
  })

  it('says when it is not known to be done', async () => {
    over['POST /unsubscribe'] = refusal(500)
    await open()
    await click('lead-off')
    await confirm()
    expect([toasts.value[0].message, one('lead-unsubscribed')]).toEqual(['The server could not confirm it. Search again to see what is stored.', undefined])
  })
})

it('goes to the sign-in once the session has ended', async () => {
  for (const [path, act] of [
    ['GET ?reason=&page=1', () => {}],
    ['PUT /a1', () => click('lead-done-button')],
    ['GET /a1/letter', () => click('lead-write')],
    ['POST /a1/letter/preview', async () => { await click('lead-write'); await view('Preview') }],
    ['POST /a1/letter', async () => { await click('lead-write'); await click('letter-send') }],
    ['POST /search', () => search('ada')],
    ['POST /unsubscribe', async () => { await click('lead-off'); await confirm() }],
  ]) {
    app?.unmount()
    over = { [path]: ended }
    await open()
    await act()
    expect([path, at()]).toEqual([path, '/admin/login'])
  }
})

it('knows who an admin is, and what 14 days are', () => {
  expect([adminSays('x1', null), adminSays('x1', admins), adminSays('1', admins)]).toEqual(['', 'eve@example.com', 'the superadmin'])
  const ago = (days) => new Date(Date.now() - days * 24 * 60 * 60 * 1000).toISOString()
  expect([recently(null), recently(ago(13.9)), recently(ago(14.1))]).toEqual([false, true, false])
})
