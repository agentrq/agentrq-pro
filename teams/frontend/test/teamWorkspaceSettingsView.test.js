// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * A team workspace's settings page: General, its mission and self-learning
 * strategy, and Git Sync, offered once an admin set up GitHub or GitLab, with
 * the tab in the URL.
 */

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { createApp, h, nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import { createRouter, createMemoryHistory, RouterView } from 'vue-router'

vi.mock('../../../agentrq/frontend/src/api', async (importOriginal) => ({
  ...(await importOriginal()),
  getGitHubConnection: vi.fn(),
  getGitLabConnection: vi.fn(),
}))
vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal()),
  listTeams: vi.fn(),
  fetchTeamWorkspaces: vi.fn(),
  getTeamWorkspace: vi.fn(),
  getTeamGitSync: vi.fn(),
  listTeamWorkspaceSkills: vi.fn(),
}))

// The Skills tab listens to the account's stream; no stream in a test.
vi.mock('../../../agentrq/frontend/src/useEventBus', () => ({
  useEventBus: () => ({ connect: () => {}, disconnect: () => {}, onEvent: () => () => {} }),
}))

const api = await import('../../../agentrq/frontend/src/api')
const teamApi = await import('../api');
const { resetGitHosts } = await import('../../../agentrq/frontend/src/composables/useGitHosts')
const { useTeamStore, rememberedTeam } = await import('../teamStore')
const { default: TeamWorkspaceSettingsView } = await import('../views/TeamWorkspaceSettingsView.vue')

const Blank = { render: () => h('div') }
const flush = async () => {
  for (let i = 0; i < 10; i++) await new Promise((r) => setTimeout(r, 0))
  await nextTick()
}

let app
let el
let router

async function mount(path) {
  const pinia = createPinia()
  setActivePinia(pinia)
  useTeamStore().upsert({ id: 'tm1', name: 'Core', version: 3 })
  router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: Blank },
      { path: '/:rest(.*)*', component: Blank },
      { path: '/teams/:teamId/team-workspaces/:teamWorkspaceId/settings', component: TeamWorkspaceSettingsView },
    ],
  })
  await router.push(path)
  await router.isReady()
  el = document.createElement('div')
  document.body.append(el)
  app = createApp({ render: () => h(RouterView) }).use(pinia).use(router)
  app.mount(el)
  await flush()
}

const $ = (sel) => el.querySelector(sel)
const text = (node) => node?.textContent.replace(/\s+/g, ' ').trim()
const tabs = () => [...el.querySelectorAll('[role=tab]')].map(text)

beforeEach(() => {
  vi.clearAllMocks()
  resetGitHosts()
  localStorage.clear()
  teamApi.listTeams.mockResolvedValue({ teams: [{ id: 'tm1', name: 'Core', version: 3 }] })
  teamApi.fetchTeamWorkspaces.mockResolvedValue({ workspaces: [{ id: 'w1', name: 'api', sharedName: 'Backend', teamWorkspaceId: 't1' }] })
  teamApi.getTeamWorkspace.mockResolvedValue({ id: 't1', name: 'Backend', mission: 'Ship.' })
  teamApi.getTeamGitSync.mockResolvedValue({ enabled: false })
  teamApi.listTeamWorkspaceSkills.mockResolvedValue({ skills: [{ id: 's1', name: 'release', description: 'Ship it.', fileCount: 1, totalBytes: 10 }] })
  api.getGitHubConnection.mockResolvedValue({ enabled: true, installations: [] })
  api.getGitLabConnection.mockResolvedValue({ enabled: false })
})

afterEach(() => {
  app?.unmount()
  el?.remove()
})

describe('a team workspace\'s settings', () => {
  it('opens on General, naming the team workspace and its team', async () => {
    await mount('/teams/tm1/team-workspaces/t1/settings')
    expect(text($('[data-test=tw-settings-name]'))).toBe('Backend')
    expect(text($('[data-test=team-workspace-settings] h1 + p'))).toBe('Team workspace settings · Core')
    expect(tabs()).toEqual(['General', 'Skills', 'Git Sync'])
    expect($('#tw-mission').value).toBe('Ship.')
    expect(teamApi.getTeamWorkspace).toHaveBeenCalledWith('tm1', 't1')
    expect($('[data-test=git-sync-form]')).toBeNull()
  })

  it('moves to Git Sync in the URL, for the team workspace\'s skills', async () => {
    await mount('/teams/tm1/team-workspaces/t1/settings')
    ;[...el.querySelectorAll('[role=tab]')].find((t) => text(t) === 'Git Sync').click()
    await flush()
    expect(router.currentRoute.value.fullPath).toBe('/teams/tm1/team-workspaces/t1/settings?tab=git')
    expect(teamApi.getTeamGitSync).toHaveBeenCalledWith('tm1', 't1')
    expect($('[data-test=git-sync-form]')).not.toBeNull()
  })

  it('lists the skills this team workspace owns on its Skills tab, offering no other', async () => {
    teamApi.fetchTeamWorkspaces.mockResolvedValue({ workspaces: [
      { id: 'w1', name: 'api', sharedName: 'Backend', teamWorkspaceId: 't1' },
      { id: 'w2', name: 'web', sharedName: 'Docs', teamWorkspaceId: 't2' },
    ] })
    await mount('/teams/tm1/team-workspaces/t2/settings?tab=skills')
    expect(teamApi.listTeamWorkspaceSkills).toHaveBeenCalledWith('tm1', 't2')
    expect([...el.querySelectorAll('[data-test=tws-row-name]')].map(text)).toEqual(['release'])
    expect($('[data-test=tws-pick]')).toBeNull()
    expect($('[data-test=tws-name]')).toBeNull()
    app.unmount()
    el.remove()

    await mount('/teams/tm1/team-workspaces/t9/settings?tab=skills')
    expect($('[data-test=tws-none]')).not.toBeNull()
  })

  it('offers no Git Sync until an admin sets up a host, and names an unknown one plainly', async () => {
    api.getGitHubConnection.mockResolvedValue({ enabled: false })
    teamApi.fetchTeamWorkspaces.mockResolvedValue({ workspaces: [] })
    await mount('/teams/tm1/team-workspaces/t9/settings?tab=git')
    expect(tabs()).toEqual(['General', 'Skills'])
    expect(text($('[data-test=tw-settings-name]'))).toBe('Team workspace')
    expect(teamApi.getTeamGitSync).not.toHaveBeenCalled()
    expect($('#tw-mission')).not.toBeNull()
  })

  it('goes back to Me when you are no longer in the team, and stays for other failures', async () => {
    teamApi.fetchTeamWorkspaces.mockRejectedValueOnce(Object.assign(new Error('boom'), { status: 500 }))
    await mount('/teams/tm1/team-workspaces/t1/settings')
    expect(router.currentRoute.value.path).toBe('/teams/tm1/team-workspaces/t1/settings')
    app.unmount()
    el.remove()

    teamApi.fetchTeamWorkspaces.mockRejectedValueOnce(Object.assign(new Error('gone'), { status: 404 }))
    await mount('/teams/tm1/team-workspaces/t1/settings')
    expect(router.currentRoute.value.path).toBe('/')
    expect(rememberedTeam()).toBe('')
  })
})

describe('a team workspace\'s settings while the server is away', () => {
  it('reads the team workspace, and offers Git Sync, once the server is back', async () => {
    const away = Object.assign(new Error('server is busy'), { status: 503 })
    teamApi.fetchTeamWorkspaces.mockRejectedValueOnce(away)
    teamApi.getTeamWorkspace.mockRejectedValueOnce(away)
    api.getGitHubConnection.mockRejectedValueOnce(away)
    api.getGitLabConnection.mockRejectedValueOnce(away)
    await mount('/teams/tm1/team-workspaces/t1/settings')
    expect(text($('[data-test=team-workspace-texts]'))).toBe('The server is not available right now. Trying again…')
    expect(tabs()).toEqual(['General', 'Skills'])

    await vi.waitFor(() => expect(tabs()).toEqual(['General', 'Skills', 'Git Sync']), { timeout: 5000 })
    await vi.waitFor(() => expect($('#tw-mission')?.value).toBe('Ship.'), { timeout: 5000 })
    await vi.waitFor(() => expect(text($('[data-test=tw-settings-name]'))).toBe('Backend'), { timeout: 5000 })
  })

  it('takes a refusal as the answer, asked for once', async () => {
    teamApi.fetchTeamWorkspaces.mockRejectedValue(Object.assign(new Error('not found'), { status: 404 }))
    await mount('/teams/tm1/team-workspaces/t1/settings')
    await new Promise((r) => setTimeout(r, 1200))

    expect(teamApi.fetchTeamWorkspaces).toHaveBeenCalledTimes(1)
  })
})
