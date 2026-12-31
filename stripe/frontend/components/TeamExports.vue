<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The teams of who is signed in, each with a button that exports it with its
     projects: without a plan their own pages are closed. Nothing where they are in
     none, or the server has no teams; where they could not be read it says so. -->
<template>
  <section v-if="teams.length || error" data-test="team-exports" aria-labelledby="team-exports">
    <h2 id="team-exports" class="text-sm/6 font-bold text-ink">Export your teams</h2>
    <p class="text-xs/5 text-quiet text-pretty">Each with its projects, as one file. Your own data is exported in the settings of your account.</p>
    <div v-if="error" class="mt-3 space-y-3">
      <p role="alert" data-test="team-exports-error" :class="ERROR">{{ error }}</p>
      <button type="button" data-test="team-exports-retry" :class="SECONDARY_BUTTON" @click="load">Try again</button>
    </div>
    <ul v-else class="mt-2 border-t border-line">
      <li v-for="t in teams" :key="t.id" data-test="team-export" class="py-3 border-b border-line">
        <ExportData kind="team" :of="t.id" label="Export"><p class="text-sm/6 text-ink break-words">{{ t.name }}</p></ExportData>
      </li>
    </ul>
  </section>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import ExportData from '../../../agentrq/frontend/src/components/ExportData.vue'
import { ERROR, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { listTeams } from '../../../teams/frontend/api'

const teams = ref([])
const error = ref('')
async function load() {
  try {
    teams.value = (await listTeams()).teams
    error.value = ''
  } catch (e) {
    // Without the Teams add-on there is no such list, and nothing to say of it:
    // whoever has no plan is refused what the server does not know.
    error.value = e.status === 403 || e.status === 404 ? '' : 'Your teams could not be loaded, so they cannot be exported yet.'
  }
}
onMounted(load)
</script>
