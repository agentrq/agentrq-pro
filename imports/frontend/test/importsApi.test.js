// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The import on the wire: the file sent as it is, and a refusal that keeps its status and reasons. */

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { importAccountData, MAX_UPLOAD, TOO_LARGE } from '../api.js'

const answer = (status, body, headers = {}) => ({
  ok: status < 400,
  status,
  headers: new Headers(headers),
  json: body === undefined ? async () => { throw new SyntaxError('not JSON') } : async () => body,
})

describe('the imports API', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('posts the file as it is, gzip, and answers the queued import', async () => {
    const queued = { id: 'j1', status: 'queued', counts: { workspaces: 1 } }
    fetch.mockResolvedValue(answer(202, queued))
    const file = new Blob([new Uint8Array([0x1f, 0x8b])], { type: 'application/gzip' })
    expect(await importAccountData(file)).toEqual(queued)
    const [url, init] = fetch.mock.calls[0]
    expect(url).toBe('/api/v1/account/import')
    expect(init.method).toBe('POST')
    expect(init.body).toBe(file)
    expect(new Headers(init.headers).get('Content-Type')).toBe('application/gzip')
  })

  it('asks the server to import only with confirm', async () => {
    fetch.mockResolvedValue(answer(202, { id: 'j1', status: 'queued', counts: {} }))
    await importAccountData(new Blob(), { confirm: true })
    expect(fetch.mock.calls[0][0]).toBe('/api/v1/account/import?confirm=true')
    await importAccountData(new Blob(), { confirm: false })
    expect(fetch.mock.calls[1][0]).toBe('/api/v1/account/import')
  })

  it('takes 4 MB at most, as the server does', () => {
    expect(MAX_UPLOAD).toBe(4 * 1024 * 1024)
  })

  it('throws the server\'s sentence with its status and every reason', async () => {
    fetch.mockResolvedValue(answer(422, { error: { message: 'This file cannot be imported: a (and 1 more)', code: 422 }, reasons: ['a', 'b'] }))
    await expect(importAccountData(new Blob())).rejects.toMatchObject({
      message: 'This file cannot be imported: a (and 1 more)', status: 422, reasons: ['a', 'b'],
    })
    fetch.mockResolvedValue(answer(409, { error: { message: 'An import is already running', code: 409 } }))
    const busy = await importAccountData(new Blob()).catch((e) => e)
    expect([busy.message, busy.status, busy.reasons, busy.retryAt]).toEqual(['An import is already running', 409, [], undefined])
  })

  it('says when to try again past the daily cap', async () => {
    vi.useFakeTimers({ now: new Date('2026-12-21T10:00:00Z') })
    fetch.mockResolvedValue(answer(429, { error: { message: 'You can import 2 times a day', code: 429 }, reasons: [] }, { 'Retry-After': '90' }))
    const err = await importAccountData(new Blob()).catch((e) => e)
    expect(err.retryAt).toEqual(new Date('2026-12-21T10:01:30Z'))
    fetch.mockResolvedValue(answer(429, { error: { message: 'Slow down', code: 429 } }))
    expect((await importAccountData(new Blob()).catch((e) => e)).retryAt).toBeUndefined()
  })

  it('says what failed when the answer is not the server\'s JSON', async () => {
    fetch.mockResolvedValue(answer(413))
    await expect(importAccountData(new Blob())).rejects.toMatchObject({ message: TOO_LARGE, status: 413, reasons: [] })
    fetch.mockResolvedValue(answer(500, { error: 'not the server\'s shape' }))
    await expect(importAccountData(new Blob())).rejects.toMatchObject({ message: 'Failed to import your data', status: 500 })
  })
})
