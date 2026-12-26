// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Bare issue keys and project ids, linked to their pages only when they are
 * one of the person's teams'.
 */
import { afterEach, describe, expect, it, vi } from 'vitest'

import { REFRESH_MS, projectTextLinks } from '../composables/useTextLinks'
import { setTextLinks } from '../../../agentrq/frontend/src/utils/textLinks'
import { renderMarkdown } from '../../../agentrq/frontend/src/utils/markdown'
import { taskLinks } from '../../../agentrq/frontend/src/composables/useTaskLinks'
import projectsAddOn from '../index'

// Two teams: Platform (key PLT, two pages of projects) and Design (no key yet).
function fakeApi({ failTeams = false } = {}) {
  return {
    listTeams: vi.fn(async () => {
      if (failTeams) throw new Error('offline')
      return { teams: [{ id: 'tm1', name: 'Platform' }, { id: 'tm2', name: 'Design' }] }
    }),
    getTeamIssueKey: vi.fn(async (teamId) => (teamId === 'tm1' ? { issueKey: 'PLT' } : {})),
    searchProjects: vi.fn(async (teamId, { cursor }) => {
      if (teamId === 'tm2') return {}
      return cursor
        ? { projects: [{ id: '0kP3bOd2Lmx', name: 'Old', status: 'archived' }] }
        : { projects: [{ id: '0kP3aRt7Qwz', name: 'Checkout' }], nextCursor: 'c2' }
    }),
  }
}

const flush = () => new Promise((r) => setTimeout(r, 0))

function anchors(html) {
  const holder = document.createElement('div')
  holder.innerHTML = html
  return [...holder.querySelectorAll('a')].map((a) => [a.textContent, a.getAttribute('href'), a.getAttribute('title')])
}

afterEach(() => setTextLinks([]))

describe("the Projects add-on's text links", () => {
  it('forgets what it read, and reads again at once, for whoever signs in next', async () => {
    const links = projectTextLinks({ api: fakeApi(), now: () => 0 })
    // Forgetting before anything was read is harmless.
    links.forget()
    setTextLinks(links)
    await flush()
    expect(anchors(renderMarkdown('PLT-12'))).toHaveLength(1)
    links.forget()
    expect(links[0].resolve(['PLT-12'])).toBeNull()
    await flush()
    expect(links[0].resolve(['PLT-12'])).toEqual({ to: '/teams/tm1/issues/PLT-12' })
  })

  it('drops a read that ends after it forgot, and keeps the one begun since', async () => {
    const api = fakeApi()
    const answers = []
    api.listTeams = vi.fn(() => new Promise((resolve) => answers.push(resolve)))
    const links = projectTextLinks({ api, now: () => 0 })
    const [issues, projects] = links
    const known = () => [issues.resolve(['PLT-12']), projects.resolve(['0kP3aRt7Qwz'])]
    issues.load(() => {})
    links.forget()
    issues.load(() => {})
    expect(api.listTeams).toHaveBeenCalledTimes(2)
    answers[0]({ teams: [{ id: 'tm1' }] })
    await flush()
    expect(known()).toEqual([null, null])
    // The read under way is still the one: no third was started.
    expect(api.listTeams).toHaveBeenCalledTimes(2)
    answers[1]({ teams: [{ id: 'tm1' }] })
    await flush()
    expect(known()).toEqual([
      { to: '/teams/tm1/issues/PLT-12' },
      { to: '/teams/tm1/projects/0kP3aRt7Qwz', title: 'Checkout' },
    ])
  })

  it("links the person's teams' issue keys and projects, every status, and nothing else", async () => {
    const api = fakeApi()
    let clock = 0
    setTextLinks(projectTextLinks({ api, now: () => clock }))
    await flush()
    expect(api.searchProjects).toHaveBeenCalledWith('tm1', { status: 'backlog,notstarted,ongoing,blocked,completed,rejected,archived', limit: 50, cursor: 'c2' })
    expect(anchors(renderMarkdown('PLT-12 in 0kP3aRt7Qwz, also 0kP3bOd2Lmx; not OPS-1, development or 0kQ9xYz1Abc'))).toEqual([
      ['PLT-12', '/teams/tm1/issues/PLT-12', null],
      ['0kP3aRt7Qwz', '/teams/tm1/projects/0kP3aRt7Qwz', 'Checkout'],
      ['0kP3bOd2Lmx', '/teams/tm1/projects/0kP3bOd2Lmx', 'Old'],
    ])
    // The unknown key and id asked for a read, which waits its turn.
    expect(api.listTeams).toHaveBeenCalledTimes(1)
    clock = REFRESH_MS
    renderMarkdown('development')
    expect(api.listTeams).toHaveBeenCalledTimes(1)
    renderMarkdown('OPS-1')
    expect(api.listTeams).toHaveBeenCalledTimes(2)
    renderMarkdown('OPS-1')
    expect(api.listTeams).toHaveBeenCalledTimes(2)
    await flush()
    clock = 2 * REFRESH_MS
    renderMarkdown('0kQ9xYz1Abc')
    expect(api.listTeams).toHaveBeenCalledTimes(3)
  })

  it('stops reading a team at its last page, or at the bound', async () => {
    const api = fakeApi()
    api.searchProjects.mockImplementation(async () => ({ projects: [], nextCursor: 'more' }))
    setTextLinks(projectTextLinks({ api, now: () => 0 }))
    await flush()
    expect(api.searchProjects.mock.calls.filter(([t]) => t === 'tm1')).toHaveLength(20)
  })

  it('links nothing while the teams cannot be read, and keeps what it knew', async () => {
    let clock = 0
    const api = fakeApi()
    setTextLinks(projectTextLinks({ api, now: () => clock }))
    await flush()
    api.listTeams.mockRejectedValue(new Error('offline'))
    clock = REFRESH_MS
    renderMarkdown('OPS-1')
    await flush()
    expect(anchors(renderMarkdown('PLT-1'))).toHaveLength(1)

    const down = fakeApi({ failTeams: true })
    setTextLinks(projectTextLinks({ api: down, now: () => 0 }))
    await flush()
    expect(anchors(renderMarkdown('PLT-1 0kP3aRt7Qwz'))).toEqual([])
  })

  it("lists them in a task's Links panel, a project by its name", async () => {
    setTextLinks(projectTextLinks({ api: fakeApi(), now: () => 0 }))
    await flush()
    const { groups } = taskLinks({ messages: [{ text: 'PLT-12 for 0kP3aRt7Qwz' }] }, { origin: 'https://app.agentrq.com', linkPaths: projectsAddOn.linkPaths })
    expect(groups.map((g) => [g.kind, g.links.map((l) => [l.label, l.to])])).toEqual([
      ['issue', [['PLT-12', '/teams/tm1/issues/PLT-12']]],
      ['project', [['Checkout', '/teams/tm1/projects/0kP3aRt7Qwz']]],
    ])
    // Both drawn with the app's mark: the issue by its key, the project by its name.
    expect(groups.map((g) => g.links.map((l) => [l.mark, l.code]))).toEqual([[['agentrq', 'PLT-12']], [['agentrq', '']]])
  })

  it('reads on a first unknown candidate even before it is installed', async () => {
    const api = fakeApi()
    const [issues] = projectTextLinks({ api, now: () => 0 })
    expect(issues.resolve(['PLT-1'])).toBeNull()
    await flush()
    expect(issues.resolve(['PLT-1'])).toEqual({ to: '/teams/tm1/issues/PLT-1' })
  })

  it('reads through the add-on API by default', () => {
    expect(projectTextLinks()).toHaveLength(2)
  })
})
