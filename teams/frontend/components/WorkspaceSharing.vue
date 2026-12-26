<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Sharing your workspaces with teams (§4 of the flows). One control, two
     places: Workspace settings › Sharing lists your teams for one workspace
     (`workspace-id`), and the Manage team dialog › Your workspaces lists your
     workspaces for one team (`team-id`). A workspace shows in the team under
     its own name, as one team workspace with any teammate's of the same name.
     Turning one off asks first. A fork follows its parent, so it has no switch
     of its own. In Workspace settings a share also says what the team reads of
     the workspace: its tasks and memory, each a switch of its own, whether
     the team workspace's skills are turned on in it as they come, and whether
     its agent gets the team workspace's mission and self-learning strategy,
     each from one team at most. -->
<template>
  <div data-test="workspace-sharing">
    <!-- Which are shared is not known while the server is away: no switch says. -->
    <p v-if="waiting" role="status" data-test="sharing-waiting" class="text-[11px] text-gray-500 dark:text-zinc-400 font-medium">{{ SERVER_AWAY }}</p>
    <p v-else-if="unread" data-test="sharing-unread" class="mb-3 text-[11px] text-gray-500 dark:text-zinc-400 font-medium">What is shared didn't load. <button type="button" data-test="sharing-retry" @click="load" class="font-semibold underline underline-offset-2 text-gray-900 dark:text-white">Try again</button></p>
    <p v-else-if="rows.length === 0 && !loading" data-test="sharing-empty" class="text-[11px] text-gray-500 dark:text-zinc-400 font-medium">
      <template v-if="workspaceId">You are not in a team yet. <router-link to="/team/new" class="font-semibold underline text-gray-900 dark:text-white">Create one</router-link> or accept an invitation to share this workspace.</template>
      <template v-else>You have no workspaces to share.</template>
    </p>

    <!-- In Workspace settings each team is a card: its share switch in the
         header, and what a share holds in two groups below it, one switch a
         line, each beside its own label. In the Manage team dialog a
         workspace is a plain row. -->
    <ul v-else :class="workspaceId ? 'space-y-3' : 'divide-y divide-gray-100 dark:divide-zinc-800'">
      <li v-for="row in rows" :key="row.key" data-test="share-row"
          :class="[workspaceId ? CARD : 'py-3', row.fork ? 'opacity-60' : '']">
        <div class="flex items-center gap-4" :class="workspaceId ? 'px-4 py-3' : ''">
          <div class="flex-1 min-w-0">
            <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate">{{ row.label }}</p>
            <p v-if="row.fork" data-test="share-fork" :class="HELP">Shared with parent</p>
          </div>
          <ToggleSwitch v-if="!row.fork" data-test="share-switch" :model-value="row.on" :aria-label="`Share ${row.workspaceName} with ${row.teamName}`" :disabled="pending.has(row.key) || held" @update:model-value="toggle(row)" />
        </div>

        <div v-if="row.parts" class="grid gap-x-8 gap-y-5 lg:grid-cols-2 px-4 pt-4 pb-5 border-t border-gray-100 dark:border-zinc-800">
          <fieldset>
            <legend :class="LEGEND">Teammates can read</legend>
            <div data-test="share-parts" class="mt-3 space-y-3">
              <label v-for="p in PARTS" :key="p.key" :class="OPTION">
                <ToggleSwitch :data-test="`share-part-${p.key}`" :model-value="row.parts[p.key]" :aria-label="`Share the ${p.key} of ${row.workspaceName} with ${row.teamName}`" :disabled="pending.has(row.key) || held" @update:model-value="togglePart(row, p)" />
                {{ p.label }}
              </label>
            </div>
          </fieldset>

          <fieldset>
            <legend :class="LEGEND">This workspace uses</legend>
            <div class="mt-3 space-y-3">
              <div data-test="share-auto-opt-in">
                <label :class="OPTION">
                  <ToggleSwitch data-test="share-part-autoOptInSkills" :model-value="row.parts.autoOptInSkills" :aria-label="`Turn new team skills on in ${row.workspaceName}`" :aria-describedby="`share-help-${row.key}`" :disabled="pending.has(row.key) || held" @update:model-value="togglePart(row, AUTO_OPT_IN)" />
                  {{ AUTO_OPT_IN.label }}
                </label>
                <p :id="`share-help-${row.key}`" :class="[HELP, INDENT]">New team skills are turned on in this workspace. Skills you turn off stay off.</p>
              </div>
              <div data-test="share-team-texts" class="space-y-3">
                <div v-for="p in TEAM_TEXTS" :key="p.key">
                  <label :class="[OPTION, takenBy(row, p.key) ? 'cursor-not-allowed' : '']">
                    <ToggleSwitch :data-test="`share-part-${p.key}`" :model-value="row.parts[p.key]" :aria-label="`${p.label} of ${row.teamName} in ${row.workspaceName}`" :disabled="pending.has(row.key) || held || !!takenBy(row, p.key)" @update:model-value="togglePart(row, p)" />
                    {{ p.label }}
                  </label>
                  <p v-if="takenBy(row, p.key)" :data-test="`share-taken-${p.key}`" :class="[HELP, INDENT]">
                    {{ row.workspaceName }} uses the {{ p.text }} of {{ takenBy(row, p.key) }}: turn it off there first.
                  </p>
                </div>
              </div>
            </div>
          </fieldset>
        </div>
      </li>
    </ul>

    <Teleport to="body">
      <DeleteModal :show="!!unsharing" title="Stop sharing" confirm-label="Stop sharing"
                   :message="unsharing ? `Teammates in ${unsharing.teamName} will stop seeing ${unsharing.workspaceName} and its tasks immediately.` : ''"
                   @close="unsharing = null" @confirm="confirmUnshare" />
    </Teleport>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue';
import ToggleSwitch from '../../../agentrq/frontend/src/components/ToggleSwitch.vue';
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait';
import { listWorkspaceShares, shareWorkspace, unshareWorkspace } from '../api';
import { useTeamStore } from '../teamStore';
import { useWorkspaceStore } from '../../../agentrq/frontend/src/stores/workspaceStore';
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts';
import { useTeamMode } from '../useTeamMode';
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue';
import { HELP } from '../../../agentrq/frontend/src/utils/formStyles';

// A team's card in Workspace settings, a group's heading, one switch and its
// label, and a help line set under the label rather than the switch.
const CARD = 'rounded-xl border border-gray-200 dark:border-zinc-800 bg-white dark:bg-zinc-900';
const LEGEND = 'text-[10px] font-bold text-gray-400 dark:text-zinc-500 uppercase tracking-widest';
const OPTION = 'flex items-center gap-3 w-fit text-[13px] font-medium text-gray-800 dark:text-zinc-200 cursor-pointer';
const INDENT = 'mt-1 pl-14';

const props = defineProps({
  // One of the two: which workspace to share, or which team to share with.
  workspaceId: { type: String, default: '' },
  teamId: { type: String, default: '' },
});

// After a share or an unshare, which changes who the teammates are.
const emit = defineEmits(['changed']);

const teamStore = useTeamStore();
const workspaceStore = useWorkspaceStore();
const { notifySuccess, notifyError } = useToasts();
const { changeFailed } = useTeamMode();

// What is shared, keyed `${workspaceId}:${teamId}`.
const shared = ref(new Set());
// What each share lets the team read, by the same key; Workspace settings only.
const parts = ref(new Map());

// The parts of a workspace a share can hold back from the team.
const PARTS = [
  { key: 'tasks', label: 'Tasks' },
  { key: 'memory', label: 'Memory' },
];

// Not what the team reads but what the workspace takes from it: each skill of
// the team workspace it has made no choice about is turned on in it.
const AUTO_OPT_IN = { key: 'autoOptInSkills', label: 'Auto opt-in to team skills' };

// Also what the workspace takes: its agent gets the team workspace's mission
// and self-learning note in place of its own.
const TEAM_TEXTS = [
  { key: 'teamMission', label: 'Use team mission', text: 'mission' },
  { key: 'teamSelfLearningNote', label: 'Use team self-learning strategy', text: 'self-learning strategy' },
];

// What a share's answer says the team reads; a part it does not name is shared.
const partsOf = (s) => ({
  tasks: s?.tasks !== false,
  memory: s?.memory !== false,
  autoOptInSkills: s?.autoOptInSkills !== false,
  teamMission: s?.teamMission !== false,
  teamSelfLearningNote: s?.teamSelfLearningNote !== false,
});

function partMessage(row, key, on) {
  const text = TEAM_TEXTS.find((p) => p.key === key)?.text;
  if (text) {
    return on ? `${row.workspaceName} uses the ${text} of ${row.teamName}` : `${row.workspaceName} keeps its own ${text}`;
  }
  if (key === AUTO_OPT_IN.key) {
    return on ? `New team skills are turned on in ${row.workspaceName}` : `New team skills stay off in ${row.workspaceName}`;
  }
  return on ? `${row.teamName} now reads the ${key} of ${row.workspaceName}` : `${row.teamName} no longer reads the ${key} of ${row.workspaceName}`;
}

// A workspace takes the mission, and the self-learning strategy, of one team
// at most: the team whose share already uses the one this row's does not.
function takenBy(row, key) {
  if (row.parts[key]) return '';
  return rows.value.find((r) => r.key !== row.key && r.parts?.[key])?.teamName || '';
}

const loading = ref(true);
// The last read failed for good.
const unread = ref(false);
// What the switches show may be old, or not known: none of them changes it.
const held = computed(() => loading.value || unread.value);
const pending = ref(new Set());
const unsharing = ref(null);

const keyOf = (workspaceId, teamId) => `${workspaceId}:${teamId}`;

const workspace = computed(() => workspaceStore.getWorkspace(props.workspaceId));
const team = computed(() => teamStore.getTeam(props.teamId));

const rows = computed(() => {
  if (props.workspaceId) {
    const ws = workspace.value;
    return teamStore.teams.map((t) => row(ws, t));
  }
  return workspaceStore.workspaces.filter((w) => !w.archivedAt).map((w) => row(w, team.value));
});

function row(ws, t) {
  const key = keyOf(ws?.id ?? props.workspaceId, t?.id ?? props.teamId);
  const on = shared.value.has(key);
  return {
    key,
    workspaceId: String(ws?.id ?? props.workspaceId),
    teamId: String(t?.id ?? props.teamId),
    workspaceName: ws?.name || '',
    teamName: t?.name || '',
    label: props.workspaceId ? t?.name : ws?.name,
    fork: !!ws?.forkOfId,
    on,
    parts: on && props.workspaceId && !ws?.forkOfId ? parts.value.get(key) : null,
  };
}

/** What `workspaceId` is shared with, or which of yours `teamId` sees. */
async function fetchShares(workspaceId, teamId) {
  const next = new Set();
  const nextParts = new Map();
  if (workspaceId) {
    const res = await listWorkspaceShares(workspaceId);
    for (const s of res?.shares || []) {
      next.add(keyOf(workspaceId, s.teamId));
      nextParts.set(keyOf(workspaceId, s.teamId), partsOf(s));
    }
  } else {
    if (workspaceStore.workspaces.length === 0) await workspaceStore.fetchWorkspaces({ rethrow: true });
    // Yours among the team's shared workspaces are the ones shared.
    const mine = new Set(workspaceStore.workspaces.map((w) => String(w.id)));
    for (const w of await teamStore.loadWorkspaces(teamId)) {
      if (mine.has(String(w.id))) next.add(keyOf(w.id, teamId));
    }
  }
  return [next, nextParts];
}

// Tried again while the server is away; a newer read drops the one waiting.
const { read, abandon, waiting } = useServerWait();

async function load() {
  const { workspaceId, teamId } = props;
  abandon();
  loading.value = true;
  unread.value = false;
  try {
    [shared.value, parts.value] = await read(() => fetchShares(workspaceId, teamId));
  } catch (err) {
    unread.value = true;
    notifyError(err.message);
  } finally {
    loading.value = false;
  }
}

/**
 * A share or an unshare, against the version of the team the switch knows;
 * its answer moves the version on. One made over someone else's change reads
 * the team and the shares again.
 */
async function change(row, work, done) {
  pending.value = new Set(pending.value).add(row.key);
  try {
    const res = await work(teamStore.getTeam(row.teamId)?.version);
    teamStore.setVersion(row.teamId, res?.version);
    done(res);
    emit('changed');
  } catch (err) {
    // Not waited for: a newer read drops it, and the rest of this with it.
    if (await changeFailed(err, row.teamId) === 'conflict') load();
  } finally {
    const next = new Set(pending.value);
    next.delete(row.key);
    pending.value = next;
  }
}

function toggle(row) {
  if (row.on) {
    unsharing.value = row;
    return undefined;
  }
  return change(row, (v) => shareWorkspace(row.workspaceId, row.teamId, v), (res) => {
    shared.value = new Set(shared.value).add(row.key);
    parts.value = new Map(parts.value).set(row.key, partsOf(res));
    notifySuccess(`Shared ${row.workspaceName} with ${row.teamName}`);
  });
}

// Shares one part of a shared workspace with the team, or holds it back.
function togglePart(row, part) {
  const next = { ...row.parts, [part.key]: !row.parts[part.key] };
  return change(row, (v) => shareWorkspace(row.workspaceId, row.teamId, v, next), () => {
    parts.value = new Map(parts.value).set(row.key, next);
    notifySuccess(partMessage(row, part.key, next[part.key]));
  });
}

function confirmUnshare() {
  const row = unsharing.value;
  unsharing.value = null;
  return change(row, (v) => unshareWorkspace(row.workspaceId, row.teamId, v), () => {
    const next = new Set(shared.value);
    next.delete(row.key);
    shared.value = next;
    notifySuccess(`Stopped sharing ${row.workspaceName} with ${row.teamName}`);
  });
}

onMounted(load);
watch(() => [props.workspaceId, props.teamId], () => {
  unsharing.value = null;
  load();
});
</script>
