// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `projects` block of the server's config on the admin pages: its
// settings in sections, and a line of help for each. It names no feature, so
// the sidebar lists it under Add-ons, with the other add-ons. Its line of help
// at the top says they need Teams on too: every project is a team's.
export const adminConfig = {
  sections: {
    projects: {
      off: 'Projects are off. These limits apply again once they are turned on.',
      sections: [
        { title: 'Per team', help: 'How many projects one team may have.', keys: ['maxPerTeam', 'maxActivePerTeam'] },
        { title: 'Per project', help: 'What one project may hold.', keys: ['maxIssuesPerProject', 'maxMilestonesPerProject', 'maxWorkspacesPerProject', 'maxLinksPerProject'] },
        { title: 'Per issue', help: 'What one issue may hold.', keys: ['maxLinksPerIssue', 'maxBlockersPerIssue'] },
        { title: 'Creation rate', help: 'How fast one account may create projects and issues.', keys: ['maxCreatesPerMinute'] },
      ],
    },
  },
  help: {
    projects: 'Projects, milestones and issues for teams. Projects need Teams: turn Teams on too. Caps are counted in the database, so across all instances, and lowering one leaves what exists as it is; the creation rate is counted by each instance on its own.',
    'projects.enabled': 'Turns the projects add-on on: teams get projects and issues. Off, the server has no projects routes and teams no Projects entry; nothing stored is deleted. Takes effect at the next start. Off by default.',
    'projects.licenseKey': 'A commercial license key for the add-on, which the page checks. Without one it still works, for noncommercial use only.',
    'projects.maxPerTeam': 'The most projects one team may have, archived ones included. 0 is no cap.',
    'projects.maxActivePerTeam': 'The most projects one team may have that are not archived, completed or rejected; reopening one over it is refused too. 0 is no cap.',
    'projects.maxMilestonesPerProject': 'The most milestones one project may hold. 0 is no cap.',
    'projects.maxWorkspacesPerProject': 'The most workspaces one project may have on it. 0 is no cap.',
    'projects.maxIssuesPerProject': 'The most issues one project may hold, those an event creates included. 0 is no cap.',
    'projects.maxLinksPerProject': 'The most links one project may hold. 0 is no cap.',
    'projects.maxLinksPerIssue': 'The most links one issue may hold, those copied from its tasks\' messages included. 0 is no cap.',
    'projects.maxBlockersPerIssue': 'The most issues one issue may be blocked by. 0 is no cap.',
    'projects.maxCreatesPerMinute': 'The projects one account may create in a minute, and as many issues, at most one a second. Issues an event creates are not counted. 0 is no limit. Counted in memory, by each instance on its own.',
  },
};
