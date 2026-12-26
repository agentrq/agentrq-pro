// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * A team's issue key (PLT in PLT-12), which the add-on keeps, not the team:
 * read from its own route and held here by team, so the settings page and
 * the New project dialog agree. A team's key is `undefined` until read (or
 * when it cannot be), '' while the team has none.
 */
import { reactive, shallowRef } from 'vue';
import { getTeamIssueKey, setTeamIssueKey } from '../projectApi';

// Replaced whole when the person is forgotten: an answer still on its way
// writes to the ones it was asked for, which nothing reads any more.
const keys = shallowRef(reactive({}));

/** Team `teamId`'s key as last read: undefined, '' or 'PLT'. */
export const issueKeyOf = (teamId) => keys.value[teamId];

/**
 * What keeps a key for team `teamId`, and returns it. Taken before the server
 * is asked, so that an answer is only ever kept for who asked.
 */
export function issueKeyKeeper(teamId) {
  const mine = keys.value;
  return (key) => {
    mine[teamId] = key;
    return key;
  };
}

/** Reads team `teamId`'s key: '' while it has none. */
export async function loadIssueKey(teamId) {
  const keep = issueKeyKeeper(teamId);
  const { issueKey = '' } = await getTeamIssueKey(teamId);
  return keep(issueKey);
}

/** Sets team `teamId`'s key, once: the key the server answers. */
export async function setIssueKey(teamId, key) {
  const keep = issueKeyKeeper(teamId);
  const { issueKey } = await setTeamIssueKey(teamId, key);
  return keep(issueKey);
}

/** Forgets every key: the person has left. */
export function forgetIssueKeys() {
  keys.value = reactive({});
}
