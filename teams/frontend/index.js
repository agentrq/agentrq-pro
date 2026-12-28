// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Teams, the web app's part of the server's `teams` add-on: shown only while
 * the server has it on (see src/addons.js for the slots it fills). Other
 * add-ons add to a team through its registry, the `teams` key of their
 * objects (README.md, registry.js).
 */
import * as teamApi from './api';
import TeamMemorySources from './components/TeamMemorySources.vue';
import TeamPanoShare from './components/TeamPanoShare.vue';
import TeamSharingTab from './components/TeamSharingTab.vue';
import TeamsOfLeavers from './components/TeamsOfLeavers.vue';
import TeamTextNotice from './components/TeamTextNotice.vue';
import teamPageMode from './pageMode';
import { teamPageRoutes } from './registry';
import shell, { pages } from './shell';
import teamSkillGroup from './skillGroup';
import { teamWebMCP } from './webmcp';
import { teamTextInUse } from './useTeamTexts';

// Its REST calls, which its WebMCP tools make: every one but a file's link,
// which a page renders.
const api = Object.fromEntries(Object.entries(teamApi).filter(([name]) => name !== 'teamFileUrl'));

const SHARING_ICON = 'M17 20h5v-2a3 3 0 00-5.356-1.857M17 20H7m10 0v-2c0-.656-.126-1.283-.356-1.857M7 20H2v-2a3 3 0 015.356-1.857M7 20v-2c0-.656.126-1.283.356-1.857m0 0a5.002 5.002 0 019.288 0M15 7a3 3 0 11-6 0 3 3 0 016 0zm6 3a2 2 0 11-4 0 2 2 0 014 0zM7 10a2 2 0 11-4 0 2 2 0 014 0z';

export default {
  name: 'teams',
  // Its pages (shell.js), then the team pages the add-ons give it
  // (registry.js), read once core asks for them: the bundle is handed over
  // as src/addons.js loads, after every add-on.
  get pages() {
    return [...pages, ...teamPageRoutes()];
  },
  shell,
  // Team mode: a team's shared tasks, on core's task pages under /teams/<id>.
  pageModes: [teamPageMode],
  api,
  // Sharing: which of your teams see a workspace, and as what; after Git Sync.
  workspaceSettingsTabs: [{ id: 'sharing', keepId: true, label: 'Sharing', icon: SHARING_ICON, after: 'git', component: TeamSharingTab }],
  // A doc's sharing with your teams.
  panoDocParts: [TeamPanoShare],
  // The teams somebody who left is still in, on the paused work page.
  pausedWorkParts: [TeamsOfLeavers],
  // A team workspace's mission and self-learning note, which a workspace
  // shared into it gets in place of its own: the server marks which in the
  // workspace's teamTexts.
  agentText: (answer, key) => teamTextInUse(answer?.teamTexts, key)?.[key] ?? null,
  workspaceTextNotices: [TeamTextNotice],
  // The team tools of the WebMCP catalogue, with what the add-ons add to them.
  webmcp: teamWebMCP,
  // The team skills a workspace reaches, and giving yours to the team.
  skillGroups: [teamSkillGroup],
  // A teammate's memory, in a team workspace, read on a workspace's memory page.
  memorySources: [{
    component: TeamMemorySources,
    names: (workspaceId, source) => teamApi.listTeammateMemoryNames(workspaceId, source),
    read: (workspaceId, source, name) => teamApi.getTeammateMemory(workspaceId, source, name),
  }],
  // It names no feature, so the admin's sidebar lists it under Add-ons.
  adminConfig: {
    help: {
      teams: { help: 'Teams let accounts read the workspaces their members share with them.', more: 'Limits here are counted across all instances.' },
      'teams.enabled': { help: 'Gives accounts teams to share workspaces with.', more: 'Off, nobody sees a team, and nothing stored is deleted.' },
      'teams.licenseKey': { help: 'A license key for this add-on, which the page checks.', more: "Without one, Teams runs on the server's own key or the one Projects has: a key that names Projects covers Teams too. With none that covers it, Teams stays off and its data is kept.", empty: "None, the server's or Projects' key" },
      // 0 is said in sight, and an emptied field is not saved as 0: here it is no cap, but off.
      'teams.maxInvitesPerDay': { help: 'The invitations one team may create in any 24 hours. 0 turns invitations off.', more: 'Revoked ones count too.', unit: 'a day' },
      'teams.maxInvitesPerUserPerDay': { help: 'The invitations one account may create in any 24 hours, across all its teams.', unit: 'a day', empty: 'No cap' },
      'teams.maxTeamsPerUser': { help: 'The teams one account may be in.', more: 'Past it, creating or joining a team is refused. An account already past it keeps its teams.', unit: 'teams', empty: 'No cap' },
      'teams.emailInvites': { help: 'Emails invitations when SMTP is set up.', more: 'Off, the person inviting shares the link themselves.' },
      'teams.maxSkillsPerWorkspace': { help: 'The most skills a team workspace may hold.', unit: 'skills', empty: '100' },
    },
  },
};
