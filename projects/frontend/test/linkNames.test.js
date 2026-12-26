// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The titles a task's Links panel gives issues and projects, read by their
 * team and key when first listed.
 */
import { describe, expect, it, vi } from 'vitest'
import { computed } from 'vue'

import { REFRESH_MS, linkNames } from '../composables/useLinkNames'
import { ISSUE_LINK_PATH, PROJECT_LINK_PATH } from '../utils/projects'

const flush = () => new Promise((r) => setTimeout(r, 0))

function fakeApi() {
  return {
    getIssue: vi.fn(async (teamId, ref) => {
      if (ref !== 'PLT-12') throw new Error('not found')
      return { issue: { title: 'Crash on save' } }
    }),
    getProject: vi.fn(async () => ({ project: { name: 'Checkout' } })),
  }
}

const match = (path, { pattern }) => path.match(pattern)
const issueMatch = (ref) => match(`/teams/tm1/issues/${ref}`, ISSUE_LINK_PATH)

describe("the Projects add-on's link names", () => {
  it('names a listed issue and project once read, to whatever is drawing them', async () => {
    const api = fakeApi()
    const { issue, project } = linkNames({ api, now: () => 0 })
    const names = computed(() => [
      issue(issueMatch('PLT-12')),
      issue(issueMatch('PLT-9')),
      project(match('/teams/tm1/projects/0kP3aRt7Qwz', PROJECT_LINK_PATH)),
    ])
    expect(names.value).toEqual(['', '', ''])
    await flush()
    // An issue the person cannot read has no name.
    expect(names.value).toEqual(['Crash on save', '', 'Checkout'])
    expect(api.getIssue.mock.calls).toEqual([['tm1', 'PLT-12'], ['tm1', 'PLT-9']])
    expect(api.getProject.mock.calls).toEqual([['tm1', '0kP3aRt7Qwz']])
  })

  it('reads a page again only after a while, keeping the name a failed read had', async () => {
    const api = fakeApi()
    let clock = 0
    const { issue } = linkNames({ api, now: () => clock })
    const page = issueMatch('PLT-12')
    expect(issue(page)).toBe('')
    await flush()
    clock = REFRESH_MS - 1
    expect(issue(page)).toBe('Crash on save')
    expect(api.getIssue).toHaveBeenCalledTimes(1)
    api.getIssue.mockRejectedValueOnce(new Error('offline'))
    clock = REFRESH_MS
    expect(issue(page)).toBe('Crash on save')
    await flush()
    expect(api.getIssue).toHaveBeenCalledTimes(2)
    expect(issue(page)).toBe('Crash on save')
  })

  it('drops a name once the server refuses the page or no longer has it', async () => {
    for (const status of [403, 404]) {
      const api = fakeApi()
      let clock = 0
      const { issue } = linkNames({ api, now: () => clock })
      const page = issueMatch('PLT-12')
      issue(page)
      await flush()
      api.getIssue.mockRejectedValueOnce(Object.assign(new Error('no'), { status }))
      clock = REFRESH_MS
      issue(page)
      await flush()
      expect(issue(page)).toBe('')
    }
  })

  it('reads a page once, its link ending in a slash or not', () => {
    const api = fakeApi()
    const { issue } = linkNames({ api, now: () => 0 })
    issue(issueMatch('PLT-12'))
    issue(issueMatch('PLT-12/'))
    expect(api.getIssue).toHaveBeenCalledTimes(1)
  })

  it('forgets every name, and reads again, for whoever signs in next', async () => {
    const api = fakeApi()
    const { issue, forget } = linkNames({ api, now: () => 0 })
    const name = computed(() => issue(issueMatch('PLT-12')))
    expect(name.value).toBe('')
    await flush()
    expect(name.value).toBe('Crash on save')
    forget()
    expect(name.value).toBe('')
    expect(api.getIssue).toHaveBeenCalledTimes(2)
  })

  it('drops an answer that comes after the names were forgotten, and asks again', async () => {
    const answers = []
    const api = { getIssue: vi.fn(() => new Promise((resolve, reject) => answers.push({ resolve, reject }))) }
    const { issue, forget } = linkNames({ api, now: () => 0 })
    const name = computed(() => issue(issueMatch('PLT-12')))
    expect(name.value).toBe('')
    forget()
    // Nothing was known yet: what draws the name asks for the next person all the same.
    expect(name.value).toBe('')
    expect(api.getIssue).toHaveBeenCalledTimes(2)
    answers[0].resolve({ issue: { title: "The last person's" } })
    await flush()
    expect(name.value).toBe('')
    answers[1].resolve({ issue: { title: 'Crash on save' } })
    await flush()
    expect(name.value).toBe('Crash on save')

    // Nor does a late refusal take the next person's name away.
    forget()
    expect(name.value).toBe('')
    forget()
    expect(name.value).toBe('')
    answers[3].resolve({ issue: { title: 'Crash on save' } })
    await flush()
    answers[2].reject(Object.assign(new Error('no'), { status: 403 }))
    await flush()
    expect(name.value).toBe('Crash on save')
  })

  it("reads over the app's API when given none", () => {
    expect(Object.keys(linkNames())).toEqual(['issue', 'project', 'forget'])
  })
})
