// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Teams' pages in the app's one route table: which there are, which render
 * signed out, which are mounted anew for each id, and that the navigate tool
 * names them all, only while Teams is on.
 */
import { describe, it, expect, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'

vi.mock('../../../agentrq/frontend/addons/external.js', async () => ({ default: [(await import('../index.js')).default] }))

const { routes } = await import('../../../agentrq/frontend/src/app')
const { boardReturnPath } = await import('../../../agentrq/frontend/src/utils/boardReturn')
const { createToolCatalogue } = await import('../../../agentrq/frontend/src/webmcp/tools')
const { default: teams } = await import('../index.js')

const full = (r, parent = '') => {
  const path = r.path.startsWith('/') ? r.path : `${parent.replace(/\/$/, '')}/${r.path}`
  return [{ path, meta: r.meta }, ...(r.children ?? []).flatMap((c) => full(c, path))]
}
const all = routes.flatMap((r) => full(r))
const ours = all.filter((r) => /^\/(teams?|invitations|invite)(\/|$)/.test(r.path))

// The app's pages, spelled as an agent would build them.
const DESCRIBED = [
  '/team/new', '/invitations',
  '/teams/tm1', '/teams/tm1/analytics', '/teams/tm1/pano', '/teams/tm1/pano/d1', '/teams/tm1/settings?tab=members',
  '/teams/tm1/team-workspaces/t1/settings?tab=git',
  '/teams/tm1/tasks/active', '/teams/tm1/tasks/active/ws1/t1', '/teams/tm1/tasks/scheduled/ws1/t1/instances',
  '/teams/tm1/workspaces/ws1', '/teams/tm1/workspaces/ws1/tasks/t1',
  '/teams/tm1/kanban', '/teams/tm1/kanban/chat/ws1/t1', '/teams/tm1/skills', '/teams/tm1/skills/tdd',
]

describe('Teams\' pages', () => {
  it('are its own, then the pages of yours a team has too', () => {
    expect(ours.map((r) => r.path)).toEqual([
      '/team/new',
      '/teams/:teamId',
      '/teams/:teamId/analytics',
      '/teams/:teamId/pano',
      '/teams/:teamId/pano/:docId',
      '/teams/:teamId/settings',
      '/teams/:teamId/team-workspaces/:teamWorkspaceId/settings',
      '/invitations',
      '/invite',
      // The same page as without the team, of its shared work.
      '/teams/:teamId/tasks/:filter',
      '/teams/:teamId/tasks/:filter/:workspaceId/:taskId',
      '/teams/:teamId/tasks/:filter/:workspaceId/:taskId/instances',
      '/teams/:teamId/workspaces/:id',
      '/teams/:teamId/workspaces/:id/tasks/:taskId',
      '/teams/:teamId/kanban',
      '/teams/:teamId/kanban/chat/:workspaceId/:taskId',
      '/teams/:teamId/skills',
      '/teams/:teamId/skills/:name',
    ])
  })

  // An invitation link may be opened signed out: the page offers the sign-in
  // itself and comes back to the link after it.
  it('need a sign-in, all but the invitation link', () => {
    expect(ours.filter((r) => r.meta?.public).map((r) => r.path)).toEqual(['/invite'])
  })

  it('are mounted anew for each id they read once', () => {
    expect(ours.filter((r) => r.meta?.remount).map((r) => r.path)).toEqual([
      '/teams/:teamId/pano/:docId', '/teams/:teamId/team-workspaces/:teamWorkspaceId/settings', '/teams/:teamId/skills/:name',
    ])
  })

  it('are each reached by an address an agent can build', () => {
    const router = createRouter({ history: createMemoryHistory(), routes })
    const reached = new Set(DESCRIBED.map((path) => router.resolve(path).matched.at(-1)?.path))
    expect(ours.filter((r) => !r.meta?.public && !reached.has(r.path)).map((r) => r.path)).toEqual([])
  })

  it('have a board a task form goes back to', () => {
    for (const path of ['/teams/tm1/kanban', '/teams/tm1/kanban/chat/ws1/t1']) expect(boardReturnPath(path)).toBe(path)
    expect(boardReturnPath('/teams/tm1/tasks/active')).toBe('')
  })

  it('are named by the navigate tool while Teams is on, and none while it is off', () => {
    const described = (addOns) => createToolCatalogue({ api: {}, navigate: vi.fn(), currentPage: () => ({ path: '/', params: {}, query: {} }), addOns })
      .find((t) => t.name === 'navigate').description
    for (const word of ['sharing', '/teams/<id>', '/team/new', '/invitations']) {
      expect(described([teams])).toContain(word)
      expect(described([])).not.toContain(word)
    }
  })
})
