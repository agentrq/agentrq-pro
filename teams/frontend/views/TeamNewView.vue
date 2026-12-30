<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Creating a team, and the Team side's empty state when you are in none
     (§1 of the flows). Creating one puts you in it and opens its
     invitations in the Manage team dialog, with the invite box ready. -->
<template>
  <div class="flex flex-col h-full w-full overflow-y-auto custom-scrollbar">
    <div class="w-full px-4 py-2 mb-6 shrink-0 flex flex-row items-start justify-between gap-4">
      <div class="flex flex-col min-w-0 flex-1">
        <h1 class="text-lg md:text-2xl font-black text-gray-800 dark:text-zinc-200 truncate leading-tight">{{ store.teams.length ? 'Create a team' : 'Teams' }}</h1>
        <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">Teams let you see each other's workspaces and tasks, read-only. You choose which of yours to share.</p>
      </div>
    </div>

    <div class="px-4 pb-10 max-w-xl">
      <form @submit.prevent="create" class="bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm p-4 sm:p-8 space-y-4">
        <h2 v-if="!store.teams.length" class="text-sm font-bold text-gray-900 dark:text-zinc-100">Create your first team</h2>
        <div class="space-y-2">
          <label for="team-name" :class="LABEL">Team name</label>
          <input id="team-name" ref="nameRef" v-model="name" type="text" maxlength="100" required placeholder="e.g. Core"
                 :class="FIELD" />
        </div>
        <p v-if="error" data-test="create-error" class="text-[11px] font-semibold text-red-600 dark:text-red-400">{{ error }}</p>
        <a v-if="teamLimit" :href="proLimitsMailto(error)" data-test="create-pro-link"
           class="block text-[11px] font-semibold underline underline-offset-2 text-gray-900 dark:text-white">{{ PRO_LINK_LABEL }}</a>
        <div class="flex justify-end">
          <button type="submit" :disabled="busy || !name.trim()"
                  :class="PRIMARY_BUTTON">
            {{ busy ? 'Creating…' : 'Create' }}
          </button>
        </div>
      </form>

      <section class="mt-4 bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm p-4 sm:p-8 space-y-2" data-test="team-import">
        <h2 class="text-sm font-bold text-gray-900 dark:text-zinc-100">Import a team</h2>
        <ImportData kind="team" label="Import a team" @ended="store.load()">
          Bring in a file that Export the team downloaded on another server. It is best to import your account's data first, in Your Data, and then the team. If the team came first, import its file once more after your account: that adds only what is missing. Nobody else comes in with a file, so invite your teammates afterwards. Imports take up to 32 MB.
        </ImportData>
      </section>

      <p class="mt-4 text-[11px] text-gray-500 dark:text-zinc-400 px-1" data-test="invitation-hint">
        <router-link v-if="store.pendingCount" to="/invitations" class="font-semibold underline text-gray-900 dark:text-white">
          You have {{ store.pendingCount }} invitation{{ store.pendingCount === 1 ? '' : 's' }}
        </router-link>
        <template v-else>You have no invitations.</template>
      </p>
    </div>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import { createTeam } from '../api';
import ImportData from '../../../agentrq/frontend/src/components/ImportData.vue';
import { FIELD, LABEL, PRIMARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles';
import { useTeamStore, rememberTeam } from '../teamStore';
import { teamSettings } from '../useTeamMode';
import { PRO_LINK_LABEL, isTeamLimit, proLimitsMailto } from '../proLimits';

const router = useRouter();
const store = useTeamStore();

const name = ref('');
const busy = ref(false);
const error = ref('');
const teamLimit = ref(false);
const nameRef = ref(null);

onMounted(() => nameRef.value?.focus());

async function create() {
  busy.value = true;
  error.value = '';
  teamLimit.value = false;
  try {
    const team = await createTeam(name.value.trim());
    store.upsert(team);
    rememberTeam(String(team.id));
    // The team's invitations: the next thing to do.
    await router.push(teamSettings(team.id, 'invitations'));
  } catch (err) {
    error.value = err.message;
    teamLimit.value = isTeamLimit(err);
  } finally {
    busy.value = false;
  }
}
</script>
