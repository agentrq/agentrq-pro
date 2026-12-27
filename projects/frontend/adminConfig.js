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
    projects: { help: 'Projects, milestones and issues for teams. Projects need Teams: turn Teams on too.', more: 'Caps are counted in the database, so across all instances. Lowering one leaves what exists as it is.' },
    'projects.enabled': { help: 'Gives teams projects and issues.', more: 'Off, teams have no Projects entry, and nothing stored is deleted.' },
    'projects.licenseKey': { help: 'A license key for this add-on, which the page checks.', more: "Without one, Projects run on the server's own key if that covers them. With none that does, they stay off.", empty: "None, the server's own key" },
    'projects.maxPerTeam': { help: 'The most projects one team may have, archived ones included.', unit: 'projects', empty: 'No cap' },
    'projects.maxActivePerTeam': { help: 'The most open projects one team may have.', more: 'Those that are not archived, completed or rejected. Reopening one over it is refused too.', unit: 'projects', empty: 'No cap' },
    'projects.maxMilestonesPerProject': { help: 'The most milestones one project may hold.', unit: 'milestones', empty: 'No cap' },
    'projects.maxWorkspacesPerProject': { help: 'The most workspaces one project may have on it.', unit: 'workspaces', empty: 'No cap' },
    'projects.maxIssuesPerProject': { help: 'The most issues one project may hold, those an event creates included.', unit: 'issues', empty: 'No cap' },
    'projects.maxLinksPerProject': { help: 'The most links one project may hold.', unit: 'links', empty: 'No cap' },
    'projects.maxLinksPerIssue': { help: 'The most links one issue may hold.', more: "Those copied from its tasks' messages count too.", unit: 'links', empty: 'No cap' },
    'projects.maxBlockersPerIssue': { help: 'The most issues one issue may be blocked by.', unit: 'issues', empty: 'No cap' },
    'projects.maxCreatesPerMinute': { help: 'The projects one account may create, and as many issues.', more: 'At most one a second. Issues an event creates are not counted. Each instance counts on its own.', unit: 'a minute', empty: 'No limit' },
  },
};
