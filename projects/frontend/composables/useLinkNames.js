// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The titles of the issues and projects a task's Links panel lists: a link
 * says only an issue's key or a project's id, unless whoever wrote it added
 * the title. Each page is read when first listed and kept, reactive, so the
 * panel draws the title once it arrives; one listed again after `REFRESH_MS`
 * is read again, for a rename. A page the person cannot read has no name,
 * and nobody sees another's: signing out does not reload the page, so the
 * add-on forgets them all when someone signs out or in, and drops the answers
 * still on their way.
 */
import { shallowReactive, shallowRef } from 'vue';
import { getIssue, getProject } from '../projectApi';

/** The least time between two reads of one page. */
export const REFRESH_MS = 5 * 60 * 1000;

/**
 * The names for the add-on's `linkPaths`, each given the path's match: its
 * team's id, then the issue's identifier or the project's id.
 *
 * @param {{ api?: object, now?: () => number }} [deps]
 */
export function linkNames({ api = { getIssue, getProject }, now = Date.now } = {}) {
  const names = shallowReactive(new Map());
  const readAt = new Map();
  // How often the names were forgotten: an answer to an older count is the
  // last person's. Reactive, so what is drawn asks again for one dropped.
  const forgotten = shallowRef(0);

  // A page the server refuses or no longer has loses its name; any other
  // failure keeps what was known.
  function failed(page, err) {
    if (err.status === 403 || err.status === 404) names.delete(page);
  }

  function named(page, read) {
    const asked = forgotten.value;
    if (now() - (readAt.get(page) ?? -Infinity) >= REFRESH_MS) {
      readAt.set(page, now());
      read().then(
        (name) => { if (asked === forgotten.value) names.set(page, name); },
        (err) => { if (asked === forgotten.value) failed(page, err); },
      );
    }
    return names.get(page) ?? '';
  }

  // Keyed by the page, not its path, which may end in a slash or not.
  return {
    issue: ([, teamId, ref]) => named(`${teamId}/${ref}`, async () => (await api.getIssue(teamId, ref)).issue.title),
    project: ([, teamId, projectId]) => named(`${teamId}/${projectId}`, async () => (await api.getProject(teamId, projectId)).project.name),
    forget() {
      readAt.clear();
      forgotten.value += 1;
      names.clear();
    },
  };
}
