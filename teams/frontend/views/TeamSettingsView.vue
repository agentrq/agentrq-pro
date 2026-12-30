<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- A team's settings, laid out like a workspace's: its members, the
     invitations not yet answered, the log of every change, which of your
     workspaces it sees, its export, and leaving or deleting it. Every member may change
     all of it. The tab is the route's ?tab=, so a link opens one. Each change
     names the version of the team it was made against; one made over someone
     else's change is refused, and the team is read again. -->
<template>
  <div class="flex flex-col h-full w-full min-w-0 bg-transparent overflow-y-auto custom-scrollbar" data-test="team-settings">
    <div class="w-full px-4 py-2 mb-6 shrink-0 flex flex-col min-w-0">
      <h1 class="flex text-lg md:text-2xl font-black text-gray-800 dark:text-zinc-200 leading-tight min-w-0">
        <TeamNameEditor :team="team" input-class="text-lg md:text-2xl h-9 font-black" />
      </h1>
      <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">Team settings<span v-if="members.length || !stale"> · {{ members.length }} {{ members.length === 1 ? 'member' : 'members' }}</span></p>
      <component :is="part" v-for="(part, i) in addOnParts" :key="i" :team="team" />
    </div>

    <div class="flex-1 px-4 pb-20 min-w-0">
      <div class="w-full min-w-0 flex flex-col md:flex-row gap-8">
        <div class="w-full md:w-48 shrink-0">
          <SettingsTabs :model-value="tab" :tabs="navTabs" label="Team settings" @update:model-value="select" />
        </div>

        <div class="flex-1 min-w-0">
          <div role="tabpanel" :aria-labelledby="`settings-tab-${tab}`" class="bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm overflow-hidden min-h-[500px] p-4 sm:p-8">
            <p v-if="waiting && tab !== 'workspaces'" role="status" data-test="team-settings-waiting" class="mb-4 text-[11px] text-gray-500 dark:text-zinc-400">{{ SERVER_AWAY }}</p>
            <p v-else-if="unread && tab !== 'workspaces'" data-test="team-settings-unread" class="mb-4 text-[11px] text-gray-500 dark:text-zinc-400">The team didn't load. <button type="button" data-test="team-settings-retry" @click="load" class="font-semibold underline underline-offset-2 text-gray-900 dark:text-zinc-100">Try again</button></p>

            <!-- Members: anyone removes anyone else. -->
            <section v-if="tab === 'members'" class="space-y-5">
              <ul class="divide-y divide-gray-100 dark:divide-zinc-800">
                <li v-for="m in members" :key="m.userId" data-test="member-row" class="py-2.5 flex items-center gap-3">
                  <OwnerAvatar :owner="m" size="md" />
                  <div class="flex-1 min-w-0">
                    <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate">{{ m.name || m.email }}<span v-if="m.you" class="ml-1 text-[11px] font-medium text-gray-400">(you)</span></p>
                    <p v-if="m.name" class="text-[11px] text-gray-500 dark:text-zinc-400 truncate">{{ m.email }}</p>
                  </div>
                  <button v-if="!m.you" type="button" data-test="member-remove" @click="removing = m" :disabled="busy || stale"
                          class="text-[10px] font-bold uppercase tracking-widest text-red-600 dark:text-red-400 hover:underline disabled:opacity-40">Remove</button>
                </li>
              </ul>
              <!-- Who was in the team that a file brought in, and has not joined. -->
              <div v-if="imported.length" data-test="imported-members" class="space-y-2">
                <h2 class="text-sm font-bold text-gray-900 dark:text-zinc-100">From the imported file</h2>
                <p class="text-[11px] text-gray-500 dark:text-zinc-400">They were in this team on the old server. Whoever joins with the address of the file gets back what they did. The addresses are kept for 30 days after the import, or until an invitation sent by then ends.</p>
                <ul class="divide-y divide-gray-100 dark:divide-zinc-800">
                  <li v-for="m in imported" :key="m.id" data-test="imported-row" class="py-2.5 flex items-center gap-3">
                    <div class="flex-1 min-w-0">
                      <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate">{{ m.name || m.email }}</p>
                      <p class="text-[11px] text-gray-500 dark:text-zinc-400 break-words">{{ m.email }} · {{ m.work }}</p>
                    </div>
                    <span v-if="invited(m)" data-test="imported-invited" class="text-[10px] font-bold uppercase tracking-widest text-gray-500 dark:text-zinc-400">Invited</span>
                    <button v-else type="button" data-test="imported-invite" @click="send(m.email)" :disabled="inviting || busy || stale"
                            class="text-[10px] font-bold uppercase tracking-widest text-gray-700 dark:text-zinc-200 hover:underline disabled:opacity-40">Invite</button>
                  </li>
                </ul>
                <p v-if="inviteErr" data-test="imported-error" role="alert" class="text-[11px] font-semibold text-red-600 dark:text-red-400">{{ inviteErr }}</p>
              </div>
            </section>

            <!-- Invitations: the form, then those not yet answered. -->
            <section v-else-if="tab === 'invitations'" class="space-y-5">
              <form @submit.prevent="invite" data-test="invite-form" class="space-y-2">
                <SignUpsOffNote />
                <label :class="LABEL" for="invite-email">Invite by email</label>
                <div class="flex flex-col sm:flex-row gap-2">
                  <input id="invite-email" ref="emailRef" v-model="inviteEmail" type="email" required placeholder="name@company.com" autocomplete="off"
                         :class="['min-w-0 flex-1', FIELD]" />
                  <button type="submit" :disabled="inviting || stale"
                          :class="PRIMARY_BUTTON">
                    {{ inviting ? 'Sending…' : 'Send' }}
                  </button>
                </div>
                <p v-if="inviteErr" data-test="invite-error" role="alert" class="text-[11px] font-semibold text-red-600 dark:text-red-400">{{ inviteErr }}</p>
              </form>
              <p v-if="invitations.length === 0 && !stale" data-test="invitations-empty" class="text-[11px] text-gray-500 dark:text-zinc-400">No invitation waiting for an answer.</p>
              <ul v-else-if="invitations.length" class="divide-y divide-gray-100 dark:divide-zinc-800">
                <li v-for="i in invitations" :key="i.id" data-test="invitation-row" class="py-2.5 flex flex-col sm:flex-row sm:items-center gap-2">
                  <div class="flex-1 min-w-0">
                    <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate">{{ i.email }}</p>
                    <p class="text-[11px] text-gray-500 dark:text-zinc-400"><template v-if="inviterName(i, members)">Sent by {{ inviterName(i, members) }} · </template>expires {{ expiresIn(i.expiresAt) }}</p>
                  </div>
                  <div class="flex gap-3 shrink-0">
                    <button type="button" data-test="invitation-resend" @click="resend(i)" :disabled="inviting || busy || stale" class="text-[10px] font-bold uppercase tracking-widest text-gray-700 dark:text-zinc-200 hover:underline disabled:opacity-40">Resend</button>
                    <button type="button" data-test="invitation-revoke" @click="revoke(i)" :disabled="busy || stale" class="text-[10px] font-bold uppercase tracking-widest text-red-600 dark:text-red-400 hover:underline disabled:opacity-40">Revoke</button>
                  </div>
                </li>
              </ul>
            </section>

            <!-- Activity: every change to the team, newest first. -->
            <section v-else-if="tab === 'activity'">
              <p v-if="activities === null" class="text-[11px] text-gray-400 dark:text-zinc-500">{{ waitingActivity ? SERVER_AWAY : 'Loading…' }}</p>
              <p v-else-if="activities.length === 0" data-test="activity-empty" class="text-[11px] text-gray-500 dark:text-zinc-400">Nothing yet.</p>
              <ol v-else class="space-y-3">
                <li v-for="a in activities" :key="a.id" data-test="activity-row" class="flex items-start gap-2.5">
                  <OwnerAvatar :owner="a.actor" />
                  <div class="flex-1 min-w-0">
                    <p class="text-[12px] text-gray-800 dark:text-zinc-100 break-words">{{ describeActivity(a) }}</p>
                    <p class="text-[10px] text-gray-400 dark:text-zinc-500" :title="a.createdAt">{{ timeAgo(a.createdAt) }}</p>
                  </div>
                </li>
              </ol>
              <button v-if="moreActivity" type="button" data-test="activity-more" @click="loadActivity(true)" :disabled="loadingActivity"
                      class="mt-4 text-[10px] font-bold uppercase tracking-widest text-gray-600 dark:text-zinc-300 hover:underline disabled:opacity-40">
                {{ loadingActivity ? 'Loading…' : 'Show older' }}
              </button>
            </section>

            <!-- Your workspaces, each with a switch for this team. -->
            <section v-else-if="tab === 'workspaces'" class="space-y-3">
              <p class="text-[11px] text-gray-500 dark:text-zinc-400 font-medium">Teammates in {{ team?.name }} see the workspaces you share here, and their tasks, read-only.</p>
              <WorkspaceSharing :team-id="teamId" @changed="loadTeamWorkspaces()" />
              <h4 class="pt-4 text-sm font-bold text-gray-900 dark:text-zinc-100">Team workspaces</h4>
              <p class="text-[11px] text-gray-500 dark:text-zinc-400 font-medium">Each one's settings: the mission and self-learning strategy it gives the agents of the workspaces shared into it, and where its skills are pushed.</p>
              <p v-if="waitingWorkspaces && teamWorkspaces.length === 0" class="text-[11px] text-gray-500 dark:text-zinc-400">{{ SERVER_AWAY }}</p>
              <p v-else-if="teamWorkspaces.length === 0" data-test="texts-empty" class="text-[11px] text-gray-500 dark:text-zinc-400">No workspace is shared with the team yet.</p>
              <ul v-else class="divide-y divide-gray-100 dark:divide-zinc-800 border border-gray-100 dark:border-zinc-800 rounded-sm">
                <li v-for="tw in teamWorkspaces" :key="tw.id">
                  <router-link :to="teamWorkspaceSettings(teamId, tw.id)" data-test="team-workspace"
                               class="flex items-center justify-between gap-3 px-4 py-3 text-sm font-bold text-gray-900 dark:text-zinc-100 hover:bg-gray-50 dark:hover:bg-zinc-800/50">
                    <span class="truncate">{{ tw.name }}</span>
                    <span class="shrink-0 text-[10px] font-black uppercase tracking-widest text-gray-400 dark:text-zinc-500">Settings →</span>
                  </router-link>
                </li>
              </ul>
            </section>

            <!-- The team's own file: any member exports it. -->
            <section v-else-if="tab === 'data'" class="space-y-3" data-test="team-data">
              <h4 class="text-sm font-bold text-gray-900 dark:text-zinc-100">Export the team</h4>
              <template v-if="!exportsOff.includes('team')">
                <p :class="HELP" class="max-w-prose">Download the team as one file, to bring it to another server: {{ exportsOff.includes('project') ? '' : 'its projects with all their issues, ' }}its team workspaces with their skills, and the names and email addresses of its members. Your teammates see in the activity that you did.</p>
                <p v-if="exportsOff.includes('project')" :class="HELP" class="max-w-prose" data-test="export-without-projects">The admin of this server has switched off exports of projects, so the team's projects and issues are not in the file.</p>
                <p :class="HELP" class="max-w-prose">Workspaces, tasks and Pano docs are in the export of whoever owns them. The file only says which of them the team works with, so export your account too.</p>
              </template>
              <ExportData :key="teamId" kind="team" :of="teamId" label="Export the team" />
            </section>

            <!-- Leaving, and deleting it for everyone. -->
            <section v-else class="space-y-4">
              <div class="p-6 border border-red-100 dark:border-red-900/30 bg-red-50/30 dark:bg-red-500/5 rounded-sm flex flex-col md:flex-row md:items-center justify-between gap-6 shadow-sm">
                <div class="flex-1">
                  <h4 class="text-sm font-bold text-gray-900 dark:text-zinc-100">Leave Team</h4>
                  <p class="text-[11px] text-gray-600 dark:text-zinc-400 mt-1 font-medium">Your shares to it are removed. The last member to leave deletes the team.</p>
                </div>
                <button type="button" data-test="leave" @click="confirming = 'leave'" :disabled="busy || stale"
                        :class="['whitespace-nowrap', SECONDARY_BUTTON]">Leave team</button>
              </div>
              <div class="p-6 border border-red-200 dark:border-red-900/50 bg-red-50 dark:bg-red-900/10 rounded-sm flex flex-col md:flex-row md:items-center justify-between gap-6 shadow-sm">
                <div class="flex-1">
                  <h4 class="text-sm font-bold text-red-600 dark:text-red-500">Delete Team</h4>
                  <p class="text-[11px] text-gray-600 dark:text-zinc-400 mt-1 font-medium">Delete the team for everyone in it. This action is irreversible.</p>
                </div>
                <button type="button" data-test="delete" @click="confirming = 'delete'" :disabled="busy || stale"
                        :class="['whitespace-nowrap', DANGER_BUTTON]">Delete team</button>
              </div>
            </section>
          </div>
        </div>
      </div>
    </div>

    <DeleteModal :show="!!removing" title="Remove member" confirm-label="Remove"
                 :message="removing ? `Remove ${removing.name || removing.email} from ${team?.name}? Their shared workspaces leave ${team?.name} too.` : ''"
                 @close="removing = null" @confirm="removeMember" />
    <DeleteModal :show="confirming === 'leave'" title="Leave team" confirm-label="Leave"
                 :message="members.length <= 1 ? `You are the last member: leaving deletes ${team?.name}.` : `Leave ${team?.name}? Your shares to it are removed.`"
                 @close="confirming = ''" @confirm="leave" />
    <DeleteModal :show="confirming === 'delete'" title="Delete team" confirm-label="Delete team" :confirm-text="team?.name || ''"
                 :message="`Delete ${team?.name} for everyone in it? This cannot be undone.`"
                 @close="confirming = ''" @confirm="destroy" />
    <InviteLinkModal :link="inviteLink.link" :email="inviteLink.email" :email-sent="inviteLink.emailSent" @close="inviteLink = { link: '', email: '', emailSent: false }" />
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, ref, watch } from 'vue';
import { DANGER_BUTTON, FIELD, HELP, LABEL, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles';
import { useRoute, useRouter } from 'vue-router';
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait';
import { createTeamInvitation, deleteTeam, fetchTeamActivities, leaveTeam as apiLeaveTeam, listTeamInvitations, listTeamMembers, removeTeamMember, revokeTeamInvitation } from '../api';
import { rememberTeam, useTeamStore } from '../teamStore';
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts';
import {
  describeActivity, expiresIn, inviteError, inviterName, isVersionConflict, settingsTabOf, teamSettings, teamWorkspaceSettings, timeAgo, useTeamMode,
} from '../useTeamMode';
import { teamWorkspacesOf } from '../useTeamTexts';
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue';
import { fetchUser } from '../../../agentrq/frontend/src/api';
import ExportData from '../../../agentrq/frontend/src/components/ExportData.vue';
import SignUpsOffNote from '../../../authn/frontend/components/SignUpsOffNote.vue';
import InviteLinkModal from '../components/InviteLinkModal.vue';
import OwnerAvatar from '../../../agentrq/frontend/src/components/OwnerAvatar.vue';
import SettingsTabs from '../../../agentrq/frontend/src/components/SettingsTabs.vue';
import TeamNameEditor from '../components/TeamNameEditor.vue';
import { useAddOns } from '../../../agentrq/frontend/src/addOnRegistry';
import { teamSettingsParts } from '../registry';
import WorkspaceSharing from '../components/WorkspaceSharing.vue';

// The add-ons' parts of the header, of those that are on.
const addOns = useAddOns();
const addOnParts = computed(() => teamSettingsParts(addOns.value));

const TABS = [
  { id: 'members', label: 'Members', icon: 'M17 20h5v-2a3 3 0 00-5.356-1.857M17 20H7m10 0v-2c0-.656-.126-1.283-.356-1.857M7 20H2v-2a3 3 0 015.356-1.857M7 20v-2c0-.656.126-1.283.356-1.857m0 0a5.002 5.002 0 019.288 0M15 7a3 3 0 11-6 0 3 3 0 016 0zm6 3a2 2 0 11-4 0 2 2 0 014 0zM7 10a2 2 0 11-4 0 2 2 0 014 0z' },
  { id: 'invitations', label: 'Invitations', icon: 'M3 8l7.89 5.26a2 2 0 002.22 0L21 8M5 19h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z' },
  { id: 'activity', label: 'Activity', icon: 'M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z' },
  { id: 'workspaces', label: 'Your workspaces', icon: 'M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z' },
  { id: 'data', label: 'Export', icon: 'M4 16v2a2 2 0 002 2h12a2 2 0 002-2v-2M7 10l5 5m0 0l5-5m-5 5V4' },
];
const DANGER_TAB = { id: 'danger', label: 'Danger Zone', divider: true, danger: true, icon: 'M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z' };
// An activity page; a full one may have more behind it.
const ACTIVITY_PAGE = 20;

const route = useRoute();
const router = useRouter();
const store = useTeamStore();
const { notifySuccess } = useToasts();
const { teamId, team, changeFailed } = useTeamMode();

const tab = computed(() => settingsTabOf(route));
const teamWorkspaces = computed(() => teamWorkspacesOf(store.workspacesOf(teamId.value)));
const navTabs = computed(() => [
  ...TABS.map((t) => (t.id === 'invitations' ? { ...t, badge: invitations.value.length } : t)),
  DANGER_TAB,
]);
const version = () => store.getTeam(teamId.value)?.version;

const members = ref([]);
const invitations = ref([]);
// Those an imported file names who have not joined: { id, name, email, work }.
const imported = ref([]);
const invited = (m) => invitations.value.some((i) => i.email === m.email);
const activities = ref(null);
const moreActivity = ref(false);
const loadingActivity = ref(false);
const busy = ref(false);
// Until this team's lists have been read, and while they are read again,
// nothing is changed from rows that may be old or another team's.
const stale = ref(true);
// The last read of them failed for good.
const unread = ref(false);
const removing = ref(null);
const confirming = ref('');

const inviteEmail = ref('');
const inviting = ref(false);
const inviteErr = ref('');
const inviteLink = ref({ link: '', email: '', emailSent: false });
const emailRef = ref(null);
// The kinds of file that the server's admin lets nobody export.
const exportsOff = ref([]);
onMounted(async () => {
  try {
    exportsOff.value = (await fetchUser())?.exportsOff ?? [];
  } catch { /* the server refuses what is off */ }
});

const select = (id) => router.replace(teamSettings(teamId.value, id));

// The page's reads are tried again while the server is away; a newer one, or
// another team's, drops the one waiting.
const { read, abandon, waiting } = useServerWait();
const { read: readActivity, abandon: abandonActivity, waiting: waitingActivity } = useServerWait();
const { read: readWorkspaces, abandon: abandonWorkspaces, waiting: waitingWorkspaces } = useServerWait();

// The team workspaces the Workspaces tab links to.
function loadTeamWorkspaces() {
  const id = teamId.value;
  abandonWorkspaces();
  return readWorkspaces(() => store.loadWorkspaces(id)).catch(() => {});
}

// The lists, read together, each also saying the version the team is at.
async function load() {
  const id = teamId.value;
  abandon();
  stale.value = true;
  unread.value = false;
  try {
    const [m, i] = await read(() => Promise.all([listTeamMembers(id), listTeamInvitations(id)]));
    members.value = m?.members || [];
    invitations.value = i?.invitations || [];
    imported.value = i?.imported || [];
    store.setVersion(id, i?.version ?? m?.version);
    stale.value = false;
  } catch (err) {
    unread.value = true;
    await changeFailed(err, id);
  }
  if (tab.value === 'activity') await loadActivity();
}

async function loadActivity(more = false) {
  const id = teamId.value;
  if (!more) abandonActivity();
  loadingActivity.value = true;
  try {
    // "Show older" is there only under a full page, so there is a last one.
    const before = more ? activities.value.at(-1).id : '';
    const fetch = () => fetchTeamActivities(id, { limit: ACTIVITY_PAGE, before });
    // A later page has its button to try again with.
    const res = await (more ? fetch() : readActivity(fetch));
    // "Show older" answered for a team no longer on screen.
    if (id !== teamId.value) return;
    const page = res?.activities || [];
    activities.value = more ? [...activities.value, ...page] : page;
    moreActivity.value = page.length === ACTIVITY_PAGE;
  } catch (err) {
    if (!more) activities.value = [];
    await changeFailed(err);
  } finally {
    loadingActivity.value = false;
  }
}

/**
 * A change: done against the team's version, which its answer moves on. A
 * conflict reads the team and the lists again; the rest is said.
 */
async function change(work, done) {
  const id = teamId.value;
  busy.value = true;
  try {
    const res = await work(version());
    store.setVersion(id, res?.version);
    await done?.(res);
    return true;
  } catch (err) {
    // Not waited for: a newer read drops it, and the rest of this with it.
    if (await changeFailed(err, id) === 'conflict') load();
    return false;
  } finally {
    busy.value = false;
  }
}

// Invites to team `id`, which may no longer be the one on screen when the
// answer comes: then nothing of it is written under the other.
async function send(email, id = teamId.value) {
  inviting.value = true;
  inviteErr.value = '';
  try {
    const res = await createTeamInvitation(id, email, store.getTeam(id)?.version);
    store.setVersion(id, res?.version);
    // Always the same words, whether or not that address has an account.
    notifySuccess(res?.emailSent ? 'Invitation sent' : 'Invitation created');
    // The link is shown this once, wherever you are by now.
    if (res?.link) inviteLink.value = { link: res.link, email, emailSent: !!res.emailSent };
    if (id !== teamId.value) return false;
    if (res?.invitation) invitations.value = [res.invitation, ...invitations.value.filter((i) => i.email !== email)];
    return true;
  } catch (err) {
    if (isVersionConflict(err)) {
      await changeFailed(err, id);
      load();
    } else if (id === teamId.value) {
      inviteErr.value = inviteError(err);
    } else {
      await changeFailed(err, id);
    }
    return false;
  } finally {
    inviting.value = false;
  }
}

async function invite() {
  if (await send(inviteEmail.value.trim())) inviteEmail.value = '';
}

// A new invitation in place of the old one: one pending per address.
async function resend(i) {
  const id = teamId.value;
  const revoked = await change((v) => revokeTeamInvitation(teamId.value, i.id, v), () => {
    invitations.value = invitations.value.filter((x) => x.id !== i.id);
  });
  if (revoked) await send(i.email, id);
}

const revoke = (i) => change((v) => revokeTeamInvitation(teamId.value, i.id, v), () => {
  invitations.value = invitations.value.filter((x) => x.id !== i.id);
  notifySuccess(`Invitation to ${i.email} revoked`);
});

function removeMember() {
  const m = removing.value;
  removing.value = null;
  const id = teamId.value;
  return change((v) => removeTeamMember(id, m.userId, v), () => {
    // Another team on screen by now may have the same person in it.
    if (id === teamId.value) members.value = members.value.filter((x) => x.userId !== m.userId);
    notifySuccess(`${m.name || m.email} removed`);
  });
}

// Leaving or deleting: the team goes from the switch, and you go back to Me.
function goodbye(work, message) {
  confirming.value = '';
  const id = teamId.value;
  return change(work, () => {
    store.drop(id);
    notifySuccess(message);
    // Another team opened meanwhile stays open, and stays the one remembered.
    if (id !== teamId.value) return undefined;
    rememberTeam('');
    return router.push('/');
  });
}

const leave = () => goodbye((v) => apiLeaveTeam(teamId.value, v), `You left ${team.value?.name}`);
const destroy = () => goodbye((v) => deleteTeam(teamId.value, v), `${team.value?.name} deleted`);

// Opened, or moved to another team: read it. Each tab's own list when shown.
watch(teamId, (id) => {
  if (!id) return;
  // Nothing of the team before stays under this one's name while it is read;
  // its history may still be waiting for the server.
  members.value = [];
  invitations.value = [];
  imported.value = [];
  removing.value = null;
  confirming.value = '';
  inviteEmail.value = '';
  inviteErr.value = '';
  abandonActivity();
  activities.value = null;
  moreActivity.value = false;
  loadingActivity.value = false;
  load();
  loadTeamWorkspaces();
}, { immediate: true });
watch(tab, (t, before) => {
  if (t === 'activity' && before !== 'activity') loadActivity();
  if (t === 'invitations') nextTick(() => emailRef.value?.focus());
});
</script>
