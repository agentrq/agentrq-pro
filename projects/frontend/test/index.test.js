// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The add-on as the app registers it: its name, its part of a team in
 * Teams' registry (its team pages and the section they make, the team's
 * issue key on its settings page, its team tools), its shortcuts, and where
 * an event's trigger may create an issue.
 */

import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest'
import projects from '../index.js'
import * as projectApi from '../projectApi'
import { adminConfig } from '../adminConfig'
import { projectTeamTools, projectTriggerTools } from '../webmcp'
import { teamPageRoutes, teamSections, teamSettingsParts } from '../../../teams/frontend/registry'
import { TIMELINE } from '../utils/projectGlyphs'
import { ISSUE_LINK_PATH, PROJECT_LINK_PATH } from '../utils/projects'
import { classifyLink, taskLinks } from '../../../agentrq/frontend/src/composables/useTaskLinks'
import { issueKeyKeeper, issueKeyOf, loadIssueKey, setIssueKey } from '../composables/useIssueKey'
import { findTriggerProject, loadTriggerTeams } from '../composables/useTriggerProjects'
import ProjectIcon from '../components/projects/ProjectIcon.vue'
import StatusIcon from '../components/projects/StatusIcon.vue'
import TeamIssueKey from '../components/projects/TeamIssueKey.vue'
import TeamProjectsView from '../views/TeamProjectsView.vue'
import TeamProjectView from '../views/TeamProjectView.vue'
import TeamIssueView from '../views/TeamIssueView.vue'

describe('the projects add-on', () => {
  it('is the server add-on\'s name, with its REST calls and config', () => {
    expect(projects.name).toBe('projects')
    expect(projects.api).toBe(projectApi)
    expect(projects.adminConfig).toBe(adminConfig)
    expect(adminConfig.features).toBeUndefined()
  })

  it('says on its config block that it needs Teams on', () => {
    expect(adminConfig.help.projects.help).toContain('Projects need Teams: turn Teams on too.')
  })

  it('names the unit of every cap, and says in the field that 0 is none', () => {
    const caps = adminConfig.sections.projects.sections.flatMap((s) => s.keys)
    for (const key of caps) expect(adminConfig.help[`projects.${key}`], key).toMatchObject({ unit: expect.any(String), empty: expect.stringMatching(/^No (cap|limit)$/) })
  })

  it('has a team\'s projects, one project and one issue as team pages, loaded when opened', async () => {
    expect(projects.teams.pages.map((p) => [p.path, p.meta])).toEqual([
      ['/projects', undefined],
      ['/projects/:projectId', { remount: true }],
      ['/issues/:issueRef', { remount: true }],
    ])
    const loaded = await Promise.all(projects.teams.pages.map((p) => p.component()))
    expect(loaded.map((m) => m.default)).toEqual([TeamProjectsView, TeamProjectView, TeamIssueView])
  })

  it('makes its pages one editable section, with Projects in the team\'s sidebar', () => {
    const [section] = projects.teams.sections
    expect(projects.teams.sections).toHaveLength(1)
    expect(['/projects', '/projects/p1', '/issues/PLT-12'].every((path) => section.pattern.test(path))).toBe(true)
    expect(['/projectsx', '/kanban', '/pano/projects'].some((path) => section.pattern.test(path))).toBe(false)
    expect(section).toMatchObject({ landing: '/projects', editable: true })
    expect(section.nav).toEqual({ label: 'Projects', to: '/projects', grid: 16, icon: TIMELINE })
  })

  it('shows the team\'s issue key on its settings page', () => {
    expect(projects.teams.settingsParts).toEqual([TeamIssueKey])
  })

  it('is read by Teams\' registry: its pages under a team, drawn while it is on, its section and its settings part', async () => {
    const routes = teamPageRoutes([projects], async (name) => name === 'projects')
    expect(routes.map((r) => [r.path, r.meta])).toEqual([
      ['/teams/:teamId/projects', { addOn: 'projects' }],
      ['/teams/:teamId/projects/:projectId', { remount: true, addOn: 'projects' }],
      ['/teams/:teamId/issues/:issueRef', { remount: true, addOn: 'projects' }],
    ])
    expect(await routes[0].component()).toBe(TeamProjectsView)
    expect(teamSections([projects])).toEqual(projects.teams.sections)
    expect(teamSettingsParts([projects])).toEqual([TeamIssueKey])
  })

  it('gives `C` and `/` to each of its screens, in scopes of its own', () => {
    expect(projects.shortcutGroups.map((g) => [g.scope, g.shortcuts.map((s) => `${s.id}:${s.key}`)])).toEqual([
      ['projects', ['new-project:c', 'focus-search:/']],
      ['issues', ['search-issues:/', 'new-issue:c']],
      ['issue', ['work-on-issue:s']],
    ])
  })

  it('lets an event\'s trigger create an issue in a project, listed under made.issues', () => {
    const [target] = projects.triggerTargets
    expect(projects.triggerTargets).toHaveLength(1)
    expect(target).toMatchObject({
      kind: 'project', label: 'project', makes: 'issue', key: 'issues', madeLabel: 'Issues',
      load: loadTriggerTeams, find: findTriggerProject, Icon: ProjectIcon, StatusIcon,
    })
    expect(target.help).toBe("A team's project: each time, an issue in it, not started.")
    expect(target.statusLabel('notstarted')).toBe('Not started')
    const issue = { id: 'i1', identifier: 'PLT-3', title: 'Fix', status: 'notstarted', projectName: 'Checkout' }
    expect(target.itemRef(issue)).toBe('PLT-3')
    expect(target.itemPlace(issue)).toBe('Checkout')
  })

  it('lists a link to an issue\'s page with a task\'s issues, by its team and identifier', () => {
    const origin = 'https://app.agentrq.com'
    expect(projects.linkPaths).toEqual([
      { ...ISSUE_LINK_PATH, name: expect.any(Function) },
      { ...PROJECT_LINK_PATH, name: expect.any(Function) },
    ])
    expect(classifyLink({ href: `${origin}/teams/tm1/issues/ENG-42/`, text: 'Crash on save' }, origin, projects.linkPaths))
      .toEqual({ kind: 'issue', key: 'tm1/ENG-42', to: '/teams/tm1/issues/ENG-42/', label: 'Crash on save', mark: 'agentrq', code: 'ENG-42', name: 'Crash on save' })
    expect(classifyLink({ href: '/teams/tm1/issues/ENG-42' }, origin, projects.linkPaths).label).toBe('ENG-42')
    // Not an identifier, or not under a team: a page like any other.
    expect(['/teams/tm1/issues/eng-42', '/teams/tm1/issues/EN-42', '/issues/ENG-42'].map((href) => classifyLink({ href }, origin, projects.linkPaths).kind))
      .toEqual(['external', 'external', 'external'])
    const { groups } = taskLinks({ body: `https://github.com/a/back/issues/2 and [Crash](${origin}/teams/tm1/issues/ENG-42)` }, { origin, linkPaths: projects.linkPaths })
    expect(groups.map((g) => [g.kind, g.links.map((l) => l.label)])).toEqual([['issue', ['back#2', 'Crash']]])
  })

  it('lists a link to a project\'s page with a task\'s projects', () => {
    const origin = 'https://app.agentrq.com'
    // Drawn with the app's mark and its name, as its id means nothing to a reader.
    expect(classifyLink({ href: '/teams/tm1/projects/0kP3aRt7Qwz', text: 'Website' }, origin, projects.linkPaths))
      .toEqual({ kind: 'project', key: 'tm1/0kP3aRt7Qwz', to: '/teams/tm1/projects/0kP3aRt7Qwz', label: 'Website', mark: 'agentrq', code: '', name: 'Website' })
  })

  it('links bare issue keys and project ids', () => {
    expect(projects.textLinks.map((l) => l.pattern.source)).toEqual(['[A-Z]{3}-\\d+', '[0-9A-Za-z]{11}'])
  })

  it('forgets the titles and links it read once someone signs in', () => {
    const forget = vi.spyOn(projects.textLinks, 'forget')
    projects.shell.signedIn()
    expect(forget).toHaveBeenCalledTimes(1)
    forget.mockRestore()
  })

  describe('once the person leaves', () => {
    const issue = '/teams/tm1/issues/PLT-12'
    const ok = (body) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } })
    const ANSWERS = [
      [/\/issues\/PLT-12$/, { issue: { title: 'Crash on save' } }],
      [/\/issue-key$/, { issueKey: 'PLT' }],
      [/\/projects(\?|$)/, { projects: [{ id: '0kP3aRt7Qwz', name: 'Checkout' }] }],
      [/\/teams$/, { teams: [{ id: 'tm1', name: 'Platform' }] }],
    ]
    const flush = () => new Promise((r) => setTimeout(r, 0))
    // What the add-on says of an issue, a project and a team's key, asking
    // the server for what it does not know.
    const shown = () => [
      projects.linkPaths[0].name(issue.match(ISSUE_LINK_PATH.pattern)),
      projects.textLinks[1].resolve(['0kP3aRt7Qwz'])?.title,
      issueKeyOf('tm1'),
    ]
    let hold

    beforeEach(() => {
      projects.shell.forgetPerson({ gone: true })
      hold = Promise.resolve()
      vi.stubGlobal('fetch', vi.fn(async (url) => {
        const held = hold
        const answer = ANSWERS.find(([path]) => path.test(url))[1]
        await held
        return ok(answer)
      }))
    })
    afterEach(() => vi.unstubAllGlobals())

    it.each([true, false])('forgets all it read for them (gone: %s)', async (gone) => {
      shown()
      loadIssueKey('tm1')
      await flush()
      expect(shown()).toEqual(['Crash on save', 'Checkout', 'PLT'])
      hold = new Promise(() => {})
      projects.shell.forgetPerson({ gone })
      expect(shown()).toEqual(['', undefined, undefined])
    })

    it('keeps nothing of an answer still on its way', async () => {
      let release
      hold = new Promise((r) => { release = r })
      shown()
      const key = loadIssueKey('tm1')
      const set = setIssueKey('tm1', 'PLT')
      const keep = issueKeyKeeper('tm1')
      await flush()
      projects.shell.forgetPerson({ gone: true })
      release()
      await Promise.all([key, set])
      keep('PLT')
      await flush()
      // Whatever is asked from here on is never answered.
      hold = new Promise(() => {})
      expect(shown()).toEqual(['', undefined, undefined])
    })
  })

  it('adds its team tools to Teams\' and what a trigger may create to the app\'s WebMCP catalog', () => {
    expect(projects.teams.webmcp).toBe(projectTeamTools)
    expect(projects.webmcp).toBe(projectTriggerTools)
  })
})
