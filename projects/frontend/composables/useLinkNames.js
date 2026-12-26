// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The titles of the issues and projects a task's Links panel lists: a link
 * says only an issue's key or a project's id, unless whoever wrote it added
 * the title. Each page is read when first listed and kept, reactive, so the
 * panel draws the title once it arrives; one listed again after `REFRESH_MS`
 * is read again, for a rename. A page the person cannot read has no name.
 */
import { shallowReactive } from 'vue';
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

  function named(path, read) {
    if (now() - (readAt.get(path) ?? -Infinity) >= REFRESH_MS) {
      readAt.set(path, now());
      // A read that fails keeps what was known.
      read().then((name) => names.set(path, name), () => {});
    }
    return names.get(path) ?? '';
  }

  return {
    issue: ([path, teamId, ref]) => named(path, async () => (await api.getIssue(teamId, ref)).issue.title),
    project: ([path, teamId, projectId]) => named(path, async () => (await api.getProject(teamId, projectId)).project.name),
  };
}
