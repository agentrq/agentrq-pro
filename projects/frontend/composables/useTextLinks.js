// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Issue keys and project ids written as bare text, in messages and docs,
 * linked to their pages: `ENG-42` when ENG is the issue key of a team the
 * person is in, and a project's id when it is a project of one of their
 * teams, with the project's name as its tooltip and its name in a task's
 * Links panel. Anything else stays text, so nothing links to a page the
 * person cannot open.
 *
 * The teams' keys and projects are read once the app installs the linkers,
 * and again when a candidate names none of them: a team joined or a project
 * made since. Never more often than `REFRESH_MS`, as most candidates (an id
 * of something else) never will. `forget()` drops them all, and
 * a read under way, once the person leaves: the page is not reloaded for the
 * next one.
 */
import { getTeamIssueKey, listTeams, searchProjects } from '../api';
import { PROJECT_STATUSES } from '../utils/projects';

/** The least time between two reads of the teams' keys and projects. */
export const REFRESH_MS = 5 * 60 * 1000;

// Archived projects come back only when named, so every status is.
const EVERY_STATUS = PROJECT_STATUSES.map((s) => s.value).join(',');
const PAGE = 50;
// A bound on the pages read for one team, past any team's cap on projects.
const MAX_PAGES = 20;

// An id names something only with a digit in it; a plain word of 11 letters
// ("development") is never one, and is not worth a read.
const ID_LIKE = /\d/;

async function teamProjects(teamId, api) {
  const projects = [];
  let cursor = '';
  for (let page = 0; page < MAX_PAGES; page += 1) {
    const rs = await api.searchProjects(teamId, { status: EVERY_STATUS, limit: PAGE, cursor });
    projects.push(...(rs.projects ?? []));
    cursor = rs.nextCursor;
    if (!cursor) break;
  }
  return projects;
}

/**
 * The two linkers, sharing what they know, for the add-on's `textLinks`, with
 * `forget` beside them.
 *
 * @param {{ api?: object, now?: () => number }} [deps]
 */
export function projectTextLinks({ api = { getTeamIssueKey, listTeams, searchProjects }, now = Date.now } = {}) {
  let teamByKey = new Map();
  let projectById = new Map();
  let changed = () => {};
  let loadedAt = -Infinity;
  let loading = null;
  // How often it was all forgotten: a read begun before is the last person's.
  let forgotten = 0;

  async function read() {
    const asked = forgotten;
    const { teams = [] } = await api.listTeams();
    const keys = new Map();
    const projects = new Map();
    await Promise.all(teams.map(async (team) => {
      const [{ issueKey = '' }, list] = await Promise.all([api.getTeamIssueKey(team.id), teamProjects(team.id, api)]);
      if (issueKey) keys.set(issueKey, team.id);
      for (const p of list) projects.set(p.id, { teamId: team.id, name: p.name });
    }));
    if (asked !== forgotten) return;
    teamByKey = keys;
    projectById = projects;
    changed();
  }

  // Read again, unless a read is under way or one was started lately. A
  // read that fails keeps what was known.
  function reload() {
    if (loading || now() - loadedAt < REFRESH_MS) return loading;
    loadedAt = now();
    const asked = forgotten;
    loading = read().catch(() => {}).finally(() => { if (asked === forgotten) loading = null; });
    return loading;
  }

  function load(onChange) {
    changed = onChange;
    return reload();
  }

  const issues = {
    pattern: /[A-Z]{3}-\d+/,
    resolve(m) {
      const teamId = teamByKey.get(m[0].slice(0, 3));
      if (!teamId) {
        reload();
        return null;
      }
      return { to: `/teams/${encodeURIComponent(teamId)}/issues/${m[0]}` };
    },
    load,
  };

  const projects = {
    pattern: /[0-9A-Za-z]{11}/,
    resolve(m) {
      const project = projectById.get(m[0]);
      if (!project) {
        if (ID_LIKE.test(m[0])) reload();
        return null;
      }
      return { to: `/teams/${encodeURIComponent(project.teamId)}/projects/${m[0]}`, title: project.name };
    },
  };

  function forget() {
    forgotten += 1;
    teamByKey = new Map();
    projectById = new Map();
    loadedAt = -Infinity;
    loading = null;
    changed();
  }

  return Object.assign([issues, projects], { forget });
}
