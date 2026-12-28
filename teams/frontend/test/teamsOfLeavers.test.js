// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Teams' part of the paused work page, mounted for real against a mocked API.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { createApp, nextTick } from 'vue';

vi.mock('../../../agentrq/frontend/src/api', async (importOriginal) => ({
  ...(await importOriginal()),
  fetchPausedWork: vi.fn(),
}));
vi.mock('../api', () => ({ listTeams: vi.fn(), listTeamMembers: vi.fn(), removeTeamMember: vi.fn() }));
const toasts = vi.hoisted(() => ({ notifySuccess: vi.fn(), notifyError: vi.fn() }));
vi.mock('../../../agentrq/frontend/src/composables/useToasts', () => ({ useToasts: () => toasts }));

import { fetchPausedWork } from '../../../agentrq/frontend/src/api';
import { listTeams, listTeamMembers, removeTeamMember } from '../api';
import { settle } from '../../../agentrq/frontend/src/composables/useSettledAnswer';
import { notifyWebMCPChange } from '../../../agentrq/frontend/src/composables/useWebMCPChanges';
import TeamsOfLeavers from '../components/TeamsOfLeavers.vue';
import teams from '..';

let app, el;
const settled = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); await nextTick(); };
const mount = async () => {
  el = document.createElement('div');
  document.body.appendChild(el);
  app = createApp(TeamsOfLeavers);
  app.mount(el);
  await settled();
};
const all = (sel) => [...document.body.querySelectorAll(sel)];
const click = async (node) => {
  node.click();
  await settled();
};
const button = (text) => all('button').filter((b) => b.textContent.trim() === text).at(-1);
const bob = { userId: 'b', name: 'Bob', email: 'bob@example.com' };
const nameless = { userId: 'n', name: '', email: 'n@example.com' };
const carol = { userId: 'c', name: 'Carol', email: 'carol@example.com' };

beforeEach(() => {
  vi.clearAllMocks();
  // The guard against a double click is tested in core.
  settle.ms = 0;
  fetchPausedWork.mockResolvedValue({ leftUserIds: ['b', 'n'] });
  listTeams.mockResolvedValue({ teams: [{ id: 't1', name: 'Release' }, { id: 't2', name: 'Docs' }] });
  listTeamMembers.mockImplementation(async (id) => (id === 't1'
    ? { members: [bob, carol], version: 3 }
    : { members: [nameless], version: 5 }));
  removeTeamMember.mockResolvedValue({ version: 4 });
});
afterEach(() => {
  app?.unmount();
  app = null;
  document.body.innerHTML = '';
});

describe("Teams' part of the paused work page", () => {
  it('is on the page', () => {
    expect(teams.pausedWorkParts).toEqual([TeamsOfLeavers]);
  });

  it('lists each team somebody who left is still in, and nobody else', async () => {
    await mount();
    expect(all('[data-test="row-teams"]').map((li) => [...li.querySelectorAll('p')].map((p) => p.textContent))).toEqual([
      ['Release', 'Bob is still a member'],
      ['Docs', 'n@example.com is still a member'],
    ]);
  });

  it.each([[['b'], []], [[], ['t']], [undefined, ['t']]])('shows nothing with leavers %j', async (leftUserIds, members) => {
    fetchPausedWork.mockResolvedValue({ leftUserIds });
    listTeamMembers.mockResolvedValue({ members, version: 1 });
    await mount();
    expect(el.querySelector('[data-test="section-teams"]')).toBeNull();
    expect(listTeams).toHaveBeenCalledTimes(leftUserIds?.length ? 1 : 0);
  });

  it('removes after asking, and reads again', async () => {
    await mount();
    await click(all('[data-test="remove-from-team"]')[0]);
    expect(document.body.textContent).toContain('Bob no longer sees what is shared with Release');
    expect(document.body.textContent).toContain('Anybody who works in Bob’s own organization loses it too.');
    expect(removeTeamMember).not.toHaveBeenCalled();
    listTeams.mockResolvedValue({ teams: [] });
    await click(button('Remove from team'));
    expect(removeTeamMember).toHaveBeenCalledWith('t1', 'b', 3);
    expect(toasts.notifySuccess).toHaveBeenCalledWith('Removed Bob from Release');
    expect(el.querySelector('[data-test="section-teams"]')).toBeNull();
  });

  it('removes nobody when the question is closed', async () => {
    await mount();
    await click(all('[data-test="remove-from-team"]')[0]);
    await click(button('Cancel'));
    expect(removeTeamMember).not.toHaveBeenCalled();
    expect(document.body.textContent).not.toContain('no longer sees');
  });

  it('says why a removal was refused, and reads again', async () => {
    removeTeamMember.mockRejectedValue(new Error('The team changed'));
    await mount();
    await click(all('[data-test="remove-from-team"]')[1]);
    await click(button('Remove from team'));
    expect(toasts.notifyError).toHaveBeenCalledWith('The team changed');
    expect(listTeams).toHaveBeenCalledTimes(2);
    expect(all('[data-test="row-teams"]')).toHaveLength(2);
  });

  it('reads again after an agent in the tab changed something', async () => {
    await mount();
    listTeams.mockResolvedValue({ teams: [] });
    notifyWebMCPChange();
    await settled();
    expect(el.querySelector('[data-test="section-teams"]')).toBeNull();
  });

  it('says why it could not read', async () => {
    listTeams.mockRejectedValue(new Error('Failed to load teams'));
    await mount();
    expect(el.querySelector('[data-test="teams-error"]').textContent).toBe('Failed to load teams');
  });
});
