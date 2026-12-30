// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import * as api from './api';
import { serverIsAway } from '../../agentrq/frontend/src/composables/useServerWait';

/**
 * The teams the signed-in user is in, the invitations waiting for them, and
 * the shared workspaces of the team on screen.
 *
 * Which team is on screen is not kept here: it is the route's `/teams/<id>`, so a
 * link says what it shows (see useTeamMode). What is kept is the last choice,
 * per browser, so the switch can offer it again.
 */
export const LAST_TEAM_KEY = 'agentrq:team';

/** The last team chosen in this browser, '' for Me. */
export function rememberedTeam(storage = globalThis.localStorage) {
  try {
    return storage?.getItem(LAST_TEAM_KEY) || '';
  } catch {
    // Storage blocked (a private window): the choice lasts this visit.
    return '';
  }
}

export function rememberTeam(teamId, storage = globalThis.localStorage) {
  try {
    if (teamId) storage?.setItem(LAST_TEAM_KEY, teamId);
    else storage?.removeItem(LAST_TEAM_KEY);
  } catch {
    // As above.
  }
}

// The API's lists, or empty: a missing field is not a crash.
const listOf = (res, key) => (Array.isArray(res?.[key]) ? res[key] : []);

export const useTeamStore = defineStore('team', () => {
  const teams = ref([]);
  const invitations = ref([]);
  const loaded = ref(false);
  // Per team, so switching back and forth draws at once.
  const workspacesByTeam = ref({});

  // Per team, the tasks under way in its workspaces, newest activity first.
  const currentByTeam = ref({});

  const pendingCount = computed(() => invitations.value.length);

  const getTeam = (teamId) => teams.value.find((t) => String(t.id) === String(teamId)) || null;

  // Reads overlap (an accept reloads while the shell's first read is out), so
  // only the latest may write, as in the workspace store.
  let latest = 0;
  // Whose lists these are, as a count: a read begun for the person before is
  // not kept for the next.
  let person = 0;

  /**
   * Teams and invitations together: the switch shows both. A failure leaves
   * both as they were — teams are an addition to the app, and a team API that
   * is down must not take the sidebar with it. `rethrow` is for a page that
   * tries again: it is told of a failure, overtaken by a newer read or not.
   */
  async function load({ rethrow = false } = {}) {
    const id = ++latest;
    const answers = await Promise.allSettled([api.listTeams(), api.listMyInvitations()]);
    const [t, i] = answers;
    if (id === latest) {
      if (t.status === 'fulfilled') teams.value = listOf(t.value, 'teams');
      if (i.status === 'fulfilled') invitations.value = listOf(i.value, 'invitations');
      loaded.value = true;
    }
    const failed = answers.filter((a) => a.status === 'rejected').map((a) => a.reason);
    // The one worth trying again, if either is.
    if (rethrow && failed.length) throw failed.find(serverIsAway) ?? failed[0];
  }

  async function loadWorkspaces(teamId) {
    const asked = person;
    const res = await api.fetchTeamWorkspaces(teamId);
    if (asked !== person) return [];
    workspacesByTeam.value = { ...workspacesByTeam.value, [teamId]: listOf(res, 'workspaces') };
    return workspacesByTeam.value[teamId];
  }

  const CURRENT_PAGE = 50;
  /** Every ongoing and blocked task of the team: what its sidebar says each member is on. */
  async function loadCurrentTasks(teamId) {
    const asked = person;
    const tasks = [];
    for (let page = null; !page || page.length === CURRENT_PAGE;) {
      page = listOf(await api.fetchTeamTasks(teamId, { status: 'ongoing,blocked', limit: CURRENT_PAGE, offset: tasks.length }), 'tasks');
      tasks.push(...page);
    }
    if (asked === person) currentByTeam.value = { ...currentByTeam.value, [teamId]: tasks };
  }

  const currentTasksOf = (teamId) => currentByTeam.value[teamId] || [];

  const workspacesOf = (teamId) => workspacesByTeam.value[teamId] || [];

  /** A team created, renamed or joined: in the list, replacing its old copy. */
  function upsert(team) {
    if (!team?.id) return;
    const rest = teams.value.filter((t) => String(t.id) !== String(team.id));
    teams.value = [...rest, { ...getTeam(team.id), ...team }].sort((a, b) => a.name.localeCompare(b.name));
  }

  /** The team read again: after someone else changed it. */
  async function refresh(teamId) {
    const asked = person;
    const team = await api.getTeam(teamId);
    if (asked !== person) return null;
    upsert(team);
    return getTeam(teamId);
  }

  /** The version a change of yours left the team at. */
  function setVersion(teamId, version) {
    if (version === undefined || version === null) return;
    teams.value = teams.value.map((t) => (String(t.id) === String(teamId) ? { ...t, version } : t));
  }

  /** A team deleted, left, or one you were removed from. */
  function drop(teamId) {
    teams.value = teams.value.filter((t) => String(t.id) !== String(teamId));
    const { [teamId]: _gone, ...rest } = workspacesByTeam.value;
    workspacesByTeam.value = rest;
    const { [teamId]: _tasks, ...others } = currentByTeam.value;
    currentByTeam.value = others;
    if (rememberedTeam() === String(teamId)) rememberTeam('');
  }

  function dropInvitation(invitationId) {
    invitations.value = invitations.value.filter((i) => String(i.id) !== String(invitationId));
  }

  /** The person has signed out, or another is signing in: nothing of theirs stays. */
  function forget() {
    latest += 1;
    person += 1;
    teams.value = [];
    invitations.value = [];
    loaded.value = false;
    workspacesByTeam.value = {};
    currentByTeam.value = {};
  }

  return {
    teams,
    invitations,
    loaded,
    workspacesByTeam,
    pendingCount,
    getTeam,
    load,
    loadWorkspaces,
    loadCurrentTasks,
    currentTasksOf,
    workspacesOf,
    upsert,
    refresh,
    setVersion,
    drop,
    dropInvitation,
    forget,
  };
});
