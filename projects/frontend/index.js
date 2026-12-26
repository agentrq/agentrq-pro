// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The projects add-on's part of the web app: a team's projects and issues,
 * registered as the app's src/addons.js reads an add-on's slots. Its pages,
 * their section, its part of a team's settings and its team tools are its
 * part of a team, under `teams`: the Teams add-on's registry (its README.md).
 *
 * The pages load when opened, as every page does; what an app page draws
 * itself (the sidebar's glyph, the issue key, the icons of a trigger's
 * project) is here at once, so it never arrives after the page around it.
 */
import * as api from './projectApi';
import { adminConfig } from './adminConfig';
import { projectTeamTools, projectTriggerTools } from './webmcp';
import { TIMELINE } from './utils/projectGlyphs';
import { ISSUE_LINK_PATH, PROJECT_LINK_PATH, issueStatusLabel } from './utils/projects';
import { projectTextLinks } from './composables/useTextLinks';
import { linkNames } from './composables/useLinkNames';
import { forgetIssueKeys } from './composables/useIssueKey';
import { findTriggerProject, loadTriggerTeams } from './composables/useTriggerProjects';
import ProjectIcon from './components/projects/ProjectIcon.vue';
import StatusIcon from './components/projects/StatusIcon.vue';
import TeamIssueKey from './components/projects/TeamIssueKey.vue';

const names = linkNames();
const textLinks = projectTextLinks();

function forgetLinks() {
  names.forget();
  textLinks.forget();
}

export default {
  name: 'projects',
  api,

  // Its part of a team, in Teams' registry.
  teams: {
    pages: [
      // A team's projects, and one project. Only a team has projects.
      { path: '/projects', component: () => import('./views/TeamProjectsView.vue') },
      { path: '/projects/:projectId', component: () => import('./views/TeamProjectView.vue'), meta: { remount: true } },
      // One issue, by its identifier ("PLT-12"), whatever project it is in.
      { path: '/issues/:issueRef', component: () => import('./views/TeamIssueView.vue'), meta: { remount: true } },
    ],

    sections: [{
      // A project's page and an issue's are Projects too.
      pattern: /^\/(projects|issues)(\/|$)/,
      // Where another team's Projects open.
      landing: '/projects',
      // Any member changes a team's projects, so its bar is not read-only.
      editable: true,
      // Work laid out over time, drawn on the projects icons' 16px grid.
      nav: { label: 'Projects', to: '/projects', grid: 16, icon: TIMELINE },
    }],

    // The team's issue key, under its name.
    settingsParts: [TeamIssueKey],

    // Its team tools, and its actions on readTeams and manageTeam.
    webmcp: projectTeamTools,
  },

  adminConfig,

  // `C` is Chat in a task, New project on the list and New issue in a
  // project: screens never in front together, and the newest registration wins.
  shortcutGroups: [
    {
      scope: 'projects',
      title: "On a team's Projects",
      shortcuts: [
        { id: 'new-project', key: 'c', label: 'New project' },
        { id: 'focus-search', key: '/', label: 'Search', hint: 'Then ↑ ↓ to move through the rows, Enter to open one, Esc to leave' },
      ],
    },
    {
      scope: 'issues',
      title: "In a project's issues",
      shortcuts: [
        { id: 'search-issues', key: '/', label: 'Search issues' },
        { id: 'new-issue', key: 'c', label: 'New issue' },
      ],
    },
    {
      scope: 'issue',
      title: 'On an issue',
      shortcuts: [
        { id: 'work-on-issue', key: 's', label: 'Work on it in my workspace', hint: 'Starts a task on it in one of your workspaces' },
      ],
    },
  ],

  // An event's trigger may create an issue in one of the person's teams'
  // projects; the event's listing has them under `made.issues`.
  triggerTargets: [{
    kind: 'project',
    label: 'project',
    makes: 'issue',
    help: "A team's project: each time, an issue in it, not started.",
    load: loadTriggerTeams,
    find: findTriggerProject,
    Icon: ProjectIcon,
    StatusIcon,
    statusLabel: issueStatusLabel,
    key: 'issues',
    madeLabel: 'Issues',
    itemRef: (issue) => issue.identifier,
    itemPlace: (issue) => issue.projectName,
  }],

  // A link to an issue's page is listed with a task's issues, a project's with
  // its projects, each under its title.
  linkPaths: [{ ...ISSUE_LINK_PATH, name: names.issue }, { ...PROJECT_LINK_PATH, name: names.project }],

  // An issue key or a project's id, written bare, links to its page.
  textLinks,

  // Neither signing out nor in reloads the page, and what was read for one
  // person is not the next one's to see. It is all in memory only, so it goes
  // whether the person is gone or only their session ended.
  shell: {
    signedIn: forgetLinks,
    forgetPerson() {
      forgetLinks();
      forgetIssueKeys();
    },
  },

  // An event's trigger may create an issue in a project, in the app's tools.
  webmcp: projectTriggerTools,
};
