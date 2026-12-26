// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The projects add-on's WebMCP tools, as the app's catalog offers them
 * while the add-on is on, with Teams, whose registry its team tools are
 * given through: each action is the API call the UI makes, and each change
 * shows on its page. Parity with the API is checked for every add-on here in
 * teams/frontend/test/webmcpCatalogue.test.js.
 */
import { describe, it, expect, vi } from 'vitest';
import { createToolCatalogue } from '../../../agentrq/frontend/src/webmcp/tools';
import teams from '../../../teams/frontend/index.js';
import projects from '../index.js';

const addOns = [teams, projects];

/** An API stand-in that records what the catalog asked of it. */
function recordingApi() {
  const calls = [];
  const stub = new Proxy({}, {
    get: (_target, method) => (...args) => {
      calls.push({ method, args });
      return Promise.resolve({ ok: true });
    },
  });
  return { stub, calls };
}

const build = () => createToolCatalogue({
  api: recordingApi().stub,
  navigate: vi.fn().mockResolvedValue(undefined),
  currentPage: () => ({ path: '/', params: {}, query: {} }),
  addOns,
});

describe('the projects tools call the interface the way the UI does', () => {
  const CASES = [
    ['manageTeam', { action: 'setIssueKey', teamId: 'tm1', issueKey: 'PLT' }, 'setTeamIssueKey', ['tm1', 'PLT']],
    ['readTeams', { action: 'issueKey', teamId: 'tm1' }, 'getTeamIssueKey', ['tm1']],
    ['readTeams', { action: 'projects', teamId: 'tm1' }, 'searchProjects', ['tm1', { q: '', status: '', limit: 0, cursor: '' }]],
    ['readTeams', { action: 'projects', teamId: 'tm1', q: 'git', status: 'all', limit: 5, cursor: 'c1' }, 'searchProjects', ['tm1', { q: 'git', status: 'all', limit: 5, cursor: 'c1' }]],
    ['readTeamProjects', { action: 'search', teamId: 'tm1' }, 'searchProjects', ['tm1', { q: '', status: '', limit: 0, cursor: '' }]],
    ['readTeamProjects', { action: 'search', teamId: 'tm1', q: 'git', status: 'active', limit: 5, cursor: 'c1' }, 'searchProjects', ['tm1', { q: 'git', status: 'active', limit: 5, cursor: 'c1' }]],
    ['readTeamProjects', { action: 'get', teamId: 'tm1', projectId: 'p1' }, 'getProject', ['tm1', 'p1']],
    ['manageTeamProjects', { action: 'create', teamId: 'tm1', name: 'Ops', issueKey: 'PLT', teamVersion: 3 }, 'createProject', ['tm1', { name: 'Ops', issueKey: 'PLT' }]],
    ['manageTeamProjects', { action: 'update', teamId: 'tm1', projectId: 'p1', status: 'ongoing', version: 2 }, 'updateProject', ['tm1', 'p1', { status: 'ongoing' }, 2]],
    ['manageTeamProjects', { action: 'delete', teamId: 'tm1', projectId: 'p1', version: 2 }, 'deleteProject', ['tm1', 'p1', 2]],
    ['manageTeamProjects', { action: 'addMilestone', teamId: 'tm1', projectId: 'p1', name: 'Schema', targetDate: '2027-01-15' }, 'createMilestone', ['tm1', 'p1', { name: 'Schema', targetDate: '2027-01-15' }]],
    ['manageTeamProjects', { action: 'updateMilestone', teamId: 'tm1', projectId: 'p1', milestoneId: 'm1', description: 'Tables', version: 4 }, 'updateMilestone', ['tm1', 'p1', 'm1', { description: 'Tables' }, 4]],
    ['manageTeamProjects', { action: 'deleteMilestone', teamId: 'tm1', projectId: 'p1', milestoneId: 'm1', version: 4 }, 'deleteMilestone', ['tm1', 'p1', 'm1', 4]],
    ['manageTeamProjects', { action: 'addLink', teamId: 'tm1', projectId: 'p1', docId: 'd1', url: 'https://ignored.test' }, 'addProjectLink', ['tm1', 'p1', { docId: 'd1' }]],
    ['manageTeamProjects', { action: 'addLink', teamId: 'tm1', projectId: 'p1', url: 'https://x.test', title: 'X' }, 'addProjectLink', ['tm1', 'p1', { url: 'https://x.test', title: 'X' }]],
    ['manageTeamProjects', { action: 'removeLink', teamId: 'tm1', projectId: 'p1', linkId: 'l1' }, 'removeProjectLink', ['tm1', 'p1', 'l1']],
    ['manageTeamProjects', { action: 'addWorkspace', teamId: 'tm1', projectId: 'p1', workspaceId: 'ws1' }, 'addProjectWorkspace', ['tm1', 'p1', 'ws1']],
    ['manageTeamProjects', { action: 'removeWorkspace', teamId: 'tm1', projectId: 'p1', workspaceId: 'ws1' }, 'removeProjectWorkspace', ['tm1', 'p1', 'ws1']],
    ['readTeamIssues', { action: 'search', teamId: 'tm1' }, 'searchIssues', ['tm1', {}]],
    ['readTeamIssues', { action: 'search', teamId: 'tm1', q: 'PLT-1', project: 'p1', assignee: 'me', workedBy: 'me', parent: 'none', limit: 5, cursor: 'c1' }, 'searchIssues',
      ['tm1', { q: 'PLT-1', project: 'p1', assignee: 'me', workedBy: 'me', parent: 'none', limit: 5, cursor: 'c1' }]],
    ['readTeamIssues', { action: 'search', teamId: 'tm1', blocked: 'true' }, 'searchIssues', ['tm1', { blocked: 'true' }]],
    ['readTeamIssues', { action: 'get', teamId: 'tm1', issueId: 'PLT-1' }, 'getIssue', ['tm1', 'PLT-1']],
    ['readTeamIssues', { action: 'history', teamId: 'tm1', issueId: 'i1' }, 'getIssueHistory', ['tm1', 'i1', { limit: 0, cursor: '' }]],
    ['readTeamIssues', { action: 'history', teamId: 'tm1', issueId: 'i1', limit: 5, cursor: 'c1' }, 'getIssueHistory', ['tm1', 'i1', { limit: 5, cursor: 'c1' }]],
    ['manageTeamIssues', { action: 'create', teamId: 'tm1', projectId: 'p1', title: 'Fix', priority: 'high' }, 'createIssue', ['tm1', { projectId: 'p1', title: 'Fix', priority: 'high' }]],
    ['manageTeamIssues', { action: 'update', teamId: 'tm1', issueId: 'i1', status: 'blocked', sortOrder: 2, version: 3 }, 'updateIssue', ['tm1', 'i1', { status: 'blocked', sortOrder: 2 }, 3]],
    ['manageTeamIssues', { action: 'delete', teamId: 'tm1', issueId: 'i1', version: 3 }, 'deleteIssue', ['tm1', 'i1', 3]],
    ['manageTeamIssues', { action: 'workOn', teamId: 'tm1', issueId: 'i1', workspaceId: 'ws1', chosenAgent: 'claude' }, 'workOnIssue', ['tm1', 'i1', { workspaceId: 'ws1', chosenAgent: 'claude' }]],
    ['manageTeamIssues', { action: 'unlinkTask', teamId: 'tm1', issueId: 'i1', taskId: 't1' }, 'unlinkIssueTask', ['tm1', 'i1', 't1']],
    ['manageTeamIssues', { action: 'addLink', teamId: 'tm1', issueId: 'i1', docId: 'd1', url: 'https://ignored.test' }, 'addIssueLink', ['tm1', 'i1', { docId: 'd1' }]],
    ['manageTeamIssues', { action: 'addLink', teamId: 'tm1', issueId: 'i1', url: 'https://x.test', title: 'X' }, 'addIssueLink', ['tm1', 'i1', { url: 'https://x.test', title: 'X' }]],
    ['manageTeamIssues', { action: 'removeLink', teamId: 'tm1', issueId: 'i1', linkId: 'l1' }, 'removeIssueLink', ['tm1', 'i1', 'l1']],
    ['manageTeamIssues', { action: 'addBlocker', teamId: 'tm1', issueId: 'i1', blockerId: 'PLT-3' }, 'addIssueBlocker', ['tm1', 'i1', 'PLT-3']],
    ['manageTeamIssues', { action: 'removeBlocker', teamId: 'tm1', issueId: 'i1', blockerId: 'i3' }, 'removeIssueBlocker', ['tm1', 'i1', 'i3']],
  ];

  it.each(CASES)('%s(%o) calls %s', async (toolName, input, method, args) => {
    const { stub, calls } = recordingApi();
    const found = createToolCatalogue({ api: stub, navigate: vi.fn(), currentPage: () => ({}), addOns }).find((t) => t.name === toolName);

    await found.execute(input, { signal: undefined });

    expect(calls).toEqual([{ method, args }]);
  });
});

describe('the grouped projects tools', () => {
  it.each(['readTeamProjects', 'manageTeamProjects', 'readTeamIssues', 'manageTeamIssues'])('%s refuses an action it does not list, naming the ones it does', (name) => {
    const found = build().find((t) => t.name === name);

    expect(() => found.execute({ action: 'explode' }, {})).toThrow(/takes an action of .*(search|create)/);
    expect(() => found.execute(undefined, {})).toThrow('not undefined');
  });

  it('shows a project change on its page, or the Projects page for one deleted', () => {
    const after = build().find((t) => t.name === 'manageTeamProjects').screen.after;

    expect(after({ action: 'update', teamId: 'tm1', projectId: 'p/1' })).toBe('/teams/tm1/projects/p%2F1');
    expect(after({ action: 'create', teamId: 'tm1' }, { project: { id: 'p2' } })).toBe('/teams/tm1/projects/p2');
    expect(after({ action: 'create', teamId: 'tm1' }, undefined)).toBe('/teams/tm1/projects');
    expect(after({ action: 'delete', teamId: 'tm1', projectId: 'p1' })).toBe('/teams/tm1/projects');
    expect(after({ action: 'get' })).toBe('/');
  });

  it('shows an issue change on its page, or the Projects page for one deleted', () => {
    const after = build().find((t) => t.name === 'manageTeamIssues').screen.after;

    expect(after({ action: 'update', teamId: 'tm1', issueId: 'i1' }, { identifier: 'PLT-1' })).toBe('/teams/tm1/issues/PLT-1');
    expect(after({ action: 'create', teamId: 'tm1' }, { issue: { identifier: 'PLT-2' } })).toBe('/teams/tm1/issues/PLT-2');
    expect(after({ action: 'workOn', teamId: 'tm1', issueId: 'i1' }, { issue: { issue: { identifier: 'PLT-3' } } })).toBe('/teams/tm1/issues/PLT-3');
    expect(after({ action: 'unlinkTask', teamId: 'tm1', issueId: 'i/1' }, null)).toBe('/teams/tm1/issues/i%2F1');
    expect(after({ action: 'create', teamId: 'tm1' }, undefined)).toBe('/teams/tm1/projects');
    expect(after({ action: 'delete', teamId: 'tm1', issueId: 'i1' })).toBe('/teams/tm1/projects');
    expect(after({ action: 'get' })).toBe('/');
  });
});

describe('what the add-on adds to the app\'s tools', () => {
  const find = (name) => build().find((t) => t.name === name);

  it('names the Projects pages, a team\'s projects and its issue key on the team tools', () => {
    expect(find('navigate').description).toContain('{pano,projects,issues}[/<id>]');
    expect(find('readTeams').inputSchema.properties.action.enum).toContain('projects');
    expect(find('readTeams').description).toContain('projects (a page of them');
    expect(find('readTeams').inputSchema.properties.action.enum).toContain('issueKey');
    expect(find('manageTeam').inputSchema.properties.action.enum).toContain('setIssueKey');
    expect(find('manageTeam').inputSchema.properties.issueKey).toBeDefined();
  });

  it('lets an event\'s trigger create an issue in a project', () => {
    expect(find('createEventTrigger').description).toContain('or an issue in a team\'s project: name workspaceId, or targetKind "project" and targetId, never both.');
    expect(Object.keys(find('createEventTrigger').inputSchema.properties).slice(0, 6)).toEqual(['eventId', 'workspaceId', 'targetKind', 'targetId', 'title', 'body']);
    expect(find('createEventTrigger').inputSchema.required).not.toContain('workspaceId');
    expect(find('createEventTrigger').inputSchema.properties.title.description).toMatch(/^Task or issue title/);
    expect(find('updateEventTrigger').description).toContain('Change what a trigger creates, and where: workspaceId for a task, or targetKind "project" and targetId for an issue, never both.');
    expect(find('listEventTasks').description).toBe('Tasks that were spawned by an event, and under made.issues the issues it created in projects.');
  });

  it('adds no team tools without Teams, only what an event\'s trigger may create', () => {
    const tools = createToolCatalogue({ api: recordingApi().stub, navigate: vi.fn(), currentPage: () => ({}), addOns: [projects] });
    const names = tools.map((t) => t.name);

    expect(['readTeams', 'readTeamProjects', 'manageTeamIssues'].some((name) => names.includes(name))).toBe(false);
    expect(tools.find((t) => t.name === 'createEventTrigger').description).toContain('or an issue in a team\'s project');
  });
});
