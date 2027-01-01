// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ fetchUser: vi.fn(), fetchWorkspaces: vi.fn(), ensureSupervisorWorkspace: vi.fn() }))
const store = vi.hoisted(() => ({ fetchWorkspaces: vi.fn() }))
vi.mock('../../../agentrq/frontend/src/api', () => api)
vi.mock('../../../agentrq/frontend/src/stores/workspaceStore', () => ({ useWorkspaceStore: () => store }))

import { keepMerged, takeMerged } from '../merged'
import { supervisorPart } from '../supervisor'

const there = { id: 'P', accountId: 'A' }

beforeEach(() => {
  vi.clearAllMocks()
  supervisorPart.forgetPerson()
  api.fetchUser.mockResolvedValue(there)
  api.fetchWorkspaces.mockResolvedValue({ workspaces: [] })
  api.ensureSupervisorWorkspace.mockResolvedValue({})
})

describe('the supervisor workspace of an account in an organization', () => {
  it('is made once where there is no workspace, and the list is read again', async () => {
    await Promise.all([supervisorPart.signedIn(), supervisorPart.signedIn()])
    await supervisorPart.signedIn()
    expect(api.fetchWorkspaces).toHaveBeenCalledExactlyOnceWith(true)
    expect(api.ensureSupervisorWorkspace).toHaveBeenCalledOnce()
    expect(store.fetchWorkspaces).toHaveBeenCalledOnce()
  })

  it('is asked for again on another account, and once the person is forgotten', async () => {
    await supervisorPart.signedIn()
    api.fetchUser.mockResolvedValue({ id: 'P', accountId: 'B' })
    await supervisorPart.signedIn()
    supervisorPart.forgetPerson()
    await supervisorPart.signedIn()
    expect(api.ensureSupervisorWorkspace).toHaveBeenCalledTimes(3)
  })

  it('is not made beside another workspace', async () => {
    api.fetchWorkspaces.mockResolvedValue({ workspaces: [{ id: '1' }] })
    await supervisorPart.signedIn()
    expect(api.ensureSupervisorWorkspace).not.toHaveBeenCalled()
  })

  it('is made beside one just moved there, its first, and its forks', async () => {
    history.replaceState(null, '', '/workspaces/1?moved=1')
    api.fetchWorkspaces.mockResolvedValue({ workspaces: [{ id: '1' }, { id: '2', forkOfId: '1' }] })
    await supervisorPart.signedIn()
    expect(api.ensureSupervisorWorkspace).toHaveBeenCalledOnce()
    supervisorPart.forgetPerson()
    api.fetchWorkspaces.mockResolvedValue({ workspaces: [{ id: '1' }, { id: '3' }] })
    await supervisorPart.signedIn()
    expect(api.ensureSupervisorWorkspace).toHaveBeenCalledOnce()
    history.replaceState(null, '', '/')
  })

  it.each([
    ['nobody', null],
    ['somebody with no account named', { id: 'P' }],
    ['somebody on the account they signed up with', { id: 'P', accountId: 'P' }],
  ])('is not looked for by %s', async (_, me) => {
    api.fetchUser.mockResolvedValue(me)
    await supervisorPart.signedIn()
    expect(api.fetchWorkspaces).not.toHaveBeenCalled()
  })

  it('that cannot be made is only logged', async () => {
    const logged = vi.spyOn(console, 'error').mockImplementation(() => {})
    const refused = new Error('refused')
    api.ensureSupervisorWorkspace.mockRejectedValue(refused)
    await supervisorPart.signedIn()
    expect(logged).toHaveBeenCalledExactlyOnceWith('Failed to set up the supervisor workspace:', refused)
    logged.mockRestore()
  })

  it('forgets with the person what their move merged', () => {
    keepMerged('8', ['api'])
    supervisorPart.forgetPerson()
    expect(takeMerged('8')).toEqual([])
  })
})
