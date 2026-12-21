// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Import data on the account page: a picked file is sent at once to be
 * checked, unless it is past what the server takes; the page then shows what
 * it would bring in, leave as it is and leave out, for the person to approve,
 * and only then sends it again to import. It says the import started, or
 * lists every reason the file was refused, or toasts any other error.
 */

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { createApp, h, nextTick } from 'vue'

const api = vi.hoisted(() => ({ importAccountData: vi.fn() }))
vi.mock('../api', async (original) => ({ ...(await original()), importAccountData: api.importAccountData }))

const { default: ImportData } = await import('../components/ImportData.vue')
const { MAX_UPLOAD, TOO_LARGE } = await import('../api')
const { toasts } = (await import('../../../agentrq/frontend/src/composables/useToasts')).useToasts()
const { timeFormat } = await import('../../../agentrq/frontend/src/composables/useTimeFormat')

const settle = () => new Promise((r) => setTimeout(r, 0))
const apps = []

function mount() {
  const el = document.createElement('div')
  document.body.append(el)
  const app = createApp({ render: () => h(ImportData) })
  app.mount(el)
  apps.push(app)
  const q = (name) => el.querySelector(`[data-test="${name}"]`)
  // Picks files as the browser's dialog would, then fires change.
  const pick = async (...files) => {
    const input = q('import-file')
    Object.defineProperty(input, 'files', { value: files, configurable: true })
    input.dispatchEvent(new Event('change'))
    await nextTick()
  }
  return { el, q, pick }
}

const gzFile = (size = 10) => new File([new Uint8Array(size)], 'agentrq-export-2026-12-21.json.gz', { type: 'application/gzip' })

beforeEach(() => {
  api.importAccountData.mockReset()
  toasts.value = []
})

afterEach(() => {
  while (apps.length) apps.pop().unmount()
  document.body.innerHTML = ''
  vi.restoreAllMocks()
})

describe('Import data', () => {
  it('opens the file dialog for a gzipped export, with a line of help', () => {
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => {})
    const { el, q } = mount()
    expect(q('import-file').getAttribute('accept')).toBe('.gz,application/gzip')
    expect(q('import-file').classList.contains('hidden')).toBe(true)
    expect(el.textContent).toContain('Imports take up to 4 MB')
    expect(q('import-rules').textContent).toContain('Each task comes in once, keeping its id.')
    expect(q('import-rules').textContent).toContain('only what was made after the file you imported last was exported')
    expect(q('import-data').textContent.trim()).toBe('Import data')
    q('import-data').click()
    expect(click).toHaveBeenCalledTimes(1)
  })

  const checked = {
    status: 'checked',
    counts: { workspaces: 1, tasks: 2, messages: 3, memories: 1, presets: 0, panoDocs: 1, settings: 0, unchanged: 4, skipped: ['task "Fix" is left out: another account holds its id'] },
  }

  it('checks the file, shows what it would do, and imports it once approved', async () => {
    let answer
    api.importAccountData.mockReturnValue(new Promise((r) => { answer = r }))
    const { q, pick } = mount()
    const file = gzFile()
    await pick(file)
    expect(api.importAccountData).toHaveBeenCalledWith(file, { confirm: false })
    expect(q('import-data').disabled).toBe(true)
    expect(q('import-data').textContent.trim()).toBe('Checking…')
    // Picking again takes the same file again.
    expect(q('import-file').value).toBe('')
    answer(checked)
    await settle()
    expect(q('import-data')).toBeNull()
    expect([...q('import-counts').querySelectorAll('li')].map((li) => li.textContent)).toEqual([
      '1 workspace', '2 tasks', '3 messages', '1 memory', '0 presets', '1 Pano doc', '0 settings',
    ])
    expect(q('import-unchanged').textContent.trim()).toBe('4 records stay as they are: older than the file you imported last, or already in your account.')
    expect(q('import-skipped').querySelector('li').textContent).toBe('task "Fix" is left out: another account holds its id')
    expect(q('import-once').textContent.trim()).toBe('Each task comes in once: what this import leaves out cannot be imported later.')
    expect(q('import-started')).toBeNull()

    api.importAccountData.mockReturnValue(new Promise((r) => { answer = r }))
    q('import-confirm').click()
    await nextTick()
    expect(api.importAccountData).toHaveBeenLastCalledWith(file, { confirm: true })
    expect(q('import-confirm').disabled).toBe(true)
    expect(q('import-confirm').textContent.trim()).toBe('Starting…')
    answer({ id: 'j1', status: 'queued', counts: checked.counts })
    await settle()
    expect(q('import-plan')).toBeNull()
    expect(q('import-data').textContent.trim()).toBe('Import data')
    expect(q('import-started').textContent.trim()).toBe('Your import has started. We\'ll email you when it\'s done.')
    expect(q('import-reasons')).toBeNull()
    expect(toasts.value).toEqual([])
  })

  it('leaves out what has nothing to say, and counts left out are optional', async () => {
    api.importAccountData.mockResolvedValue({ status: 'checked', counts: { tasks: 1, unchanged: 1 } })
    const { q, pick } = mount()
    await pick(gzFile())
    await settle()
    expect(q('import-counts').textContent).toContain('1 task')
    expect(q('import-counts').textContent).toContain('0 workspaces')
    expect(q('import-unchanged').textContent.trim()).toMatch(/^1 record stay/)
    expect(q('import-skipped')).toBeNull()
    api.importAccountData.mockResolvedValue({ status: 'checked', counts: { tasks: 1, unchanged: 0, skipped: [] } })
    await pick(gzFile())
    await settle()
    expect(q('import-unchanged')).toBeNull()
    expect(q('import-skipped')).toBeNull()
  })

  it('imports nothing when cancelled', async () => {
    api.importAccountData.mockResolvedValue(checked)
    const { q, pick } = mount()
    await pick(gzFile())
    await settle()
    q('import-cancel').click()
    await nextTick()
    expect(q('import-plan')).toBeNull()
    expect(q('import-data')).not.toBeNull()
    expect(api.importAccountData).toHaveBeenCalledTimes(1)
  })

  it('lists the reasons when the approved file is refused on its second check', async () => {
    api.importAccountData.mockResolvedValueOnce(checked).mockRejectedValueOnce(Object.assign(new Error('An import is already running'), { status: 409, reasons: [] }))
    const { q, pick } = mount()
    await pick(gzFile())
    await settle()
    q('import-confirm').click()
    await settle()
    expect(q('import-plan')).toBeNull()
    expect(q('import-started')).toBeNull()
    expect(toasts.value.map((t) => t.message)).toEqual(['An import is already running'])
  })

  it('lists every reason the server refused the file for', async () => {
    api.importAccountData.mockRejectedValue(Object.assign(new Error('This file cannot be imported: a clash (and 1 more)'), {
      status: 422, reasons: ['a clash', 'another'],
    }))
    const { q, pick } = mount()
    await pick(gzFile())
    await settle()
    const box = q('import-reasons')
    expect(box.querySelector('p').textContent).toBe('This file cannot be imported: a clash (and 1 more)')
    expect([...box.querySelectorAll('li')].map((li) => li.textContent)).toEqual(['a clash', 'another'])
    expect(q('import-started')).toBeNull()

    // A file then taken clears them.
    api.importAccountData.mockResolvedValue(checked)
    await pick(gzFile())
    expect(q('import-reasons')).toBeNull()
    await settle()
    expect(q('import-plan')).not.toBeNull()

    // One reason is said once: the message names it.
    api.importAccountData.mockRejectedValue(Object.assign(new Error('This file cannot be imported: too old'), { status: 422, reasons: ['too old'] }))
    await pick(gzFile())
    await settle()
    expect(q('import-reasons').querySelector('p').textContent).toBe('This file cannot be imported: too old')
    expect(q('import-reasons').querySelector('ul')).toBeNull()
  })

  it('toasts any other refusal, and when to try again past the daily cap', async () => {
    timeFormat.value = '24h'
    const { q, pick } = mount()
    api.importAccountData.mockRejectedValue(Object.assign(new Error('An import is already running'), { status: 409, reasons: [] }))
    await pick(gzFile())
    await settle()
    expect(toasts.value.map((t) => [t.type, t.message])).toEqual([['error', 'An import is already running']])

    toasts.value = []
    const retryAt = new Date('2026-12-21T15:30:00')
    api.importAccountData.mockRejectedValue(Object.assign(new Error('You can import 2 times a day'), { status: 429, reasons: [], retryAt }))
    await pick(gzFile())
    await settle()
    expect(toasts.value[0].message).toBe('You can import 2 times a day. Try again after Mon 15:30.')

    toasts.value = []
    api.importAccountData.mockRejectedValue(new TypeError('Failed to fetch'))
    await pick(gzFile())
    await settle()
    expect(toasts.value[0].message).toBe('Failed to fetch')
    expect(q('import-reasons')).toBeNull()
    expect(q('import-started')).toBeNull()
  })

  it('refuses a file past 4 MB without sending it', async () => {
    const { q, pick } = mount()
    await pick(gzFile(MAX_UPLOAD + 1))
    expect(api.importAccountData).not.toHaveBeenCalled()
    expect(toasts.value.map((t) => [t.type, t.message])).toEqual([['error', TOO_LARGE]])
    expect(q('import-data').disabled).toBe(false)

    api.importAccountData.mockResolvedValue(checked)
    await pick(gzFile(MAX_UPLOAD))
    expect(api.importAccountData).toHaveBeenCalledTimes(1)
  })

  it('does nothing when the dialog is closed with no file', async () => {
    const { pick } = mount()
    await pick()
    expect(api.importAccountData).not.toHaveBeenCalled()
  })
})
