<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->
<!-- The teams somebody who left is still in with this account, each with
     Remove from team: Teams' part of the paused work page (index.js). A team
     member is an account, which leaving an organization does not end. -->
<template>
  <p v-if="error" role="alert" data-test="teams-error" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
  <section v-else-if="rows.length" data-test="section-teams" aria-label="Teams">
    <h2 class="text-sm font-bold text-gray-900 dark:text-zinc-50">Teams</h2>
    <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">A member of a team still reads what is shared with it.</p>
    <ul class="mt-2 space-y-2">
      <li v-for="row in rows" :key="row.key" data-test="row-teams"
          class="p-4 flex flex-col sm:flex-row sm:items-center gap-3 bg-white dark:bg-zinc-900 border border-gray-200 dark:border-zinc-800 rounded-xl">
        <div class="min-w-0 flex-1">
          <p class="truncate text-[13px] font-medium text-gray-800 dark:text-zinc-200">{{ row.team }}</p>
          <p class="mt-1 text-[11px] text-gray-500 dark:text-zinc-400 break-words">{{ row.person }} is still a member</p>
        </div>
        <div v-settled="row.key" class="shrink-0">
          <button type="button" :class="SECONDARY_BUTTON" :disabled="removing" data-test="remove-from-team"
                  :aria-label="`Remove ${row.person} from ${row.team}`" @click="asked = row">
            Remove from team
          </button>
        </div>
      </li>
    </ul>
  </section>
  <DeleteModal :show="!!asked" title="Remove from the team?" confirm-label="Remove from team"
    :message="`${asked?.person} no longer sees what is shared with ${asked?.team}, and what they shared with it is taken back. Anybody who works in ${asked?.person}’s own organization loses it too.`"
    @close="asked = null" @confirm="remove" />
</template>

<script setup>
import { onMounted, ref } from 'vue';
import { fetchPausedWork } from '../../../agentrq/frontend/src/api';
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue';
import { useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait';
import { vSettled } from '../../../agentrq/frontend/src/composables/useSettledAnswer';
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts';
import { onWebMCPChange } from '../../../agentrq/frontend/src/composables/useWebMCPChanges';
import { SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles';
import { listTeamMembers, listTeams, removeTeamMember } from '../api';

const { notifySuccess, notifyError } = useToasts();
const { read } = useServerWait();

const rows = ref([]);
const error = ref('');
const removing = ref(false);
const asked = ref(null);

// One row for each team and each person in it who left.
async function leaversInTeams() {
  const left = new Set((await fetchPausedWork()).leftUserIds);
  if (!left.size) return [];
  const { teams } = await listTeams();
  const each = await Promise.all(teams.map(async (team) => {
    const { members, version } = await listTeamMembers(team.id);
    return members.filter((m) => left.has(m.userId)).map((m) => ({
      key: `${team.id}-${m.userId}`, teamId: team.id, userId: m.userId, version,
      team: team.name, person: m.name || m.email,
    }));
  }));
  return each.flat();
}

async function load() {
  try {
    rows.value = await read(leaversInTeams);
    error.value = '';
  } catch (e) {
    error.value = e.message;
  }
}

async function remove() {
  const row = asked.value;
  asked.value = null;
  removing.value = true;
  try {
    await removeTeamMember(row.teamId, row.userId, row.version);
    notifySuccess(`Removed ${row.person} from ${row.team}`);
  } catch (e) {
    notifyError(e.message);
  }
  // Read again either way: the team has a new version, or somebody else
  // changed it first.
  await load();
  removing.value = false;
}

onMounted(load);
// An agent in this tab may remove somebody too.
onWebMCPChange(load);
</script>
