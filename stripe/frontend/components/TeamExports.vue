<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The teams of who is signed in, each with a button that exports it with its
     projects: without a plan their own pages are closed. Nothing where they are in
     none, or the server has no teams. -->
<template>
  <section v-if="teams.length" data-test="team-exports" aria-labelledby="team-exports">
    <h2 id="team-exports" class="text-sm/6 font-bold text-ink">Export your teams</h2>
    <p class="text-xs/5 text-quiet text-pretty">Each with its projects, as one file. Your own data is exported in the settings of your account.</p>
    <ul class="mt-2 border-t border-line">
      <li v-for="t in teams" :key="t.id" data-test="team-export" class="py-3 border-b border-line">
        <ExportData kind="team" :of="t.id" label="Export"><p class="text-sm/6 text-ink break-words">{{ t.name }}</p></ExportData>
      </li>
    </ul>
  </section>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import ExportData from '../../../agentrq/frontend/src/components/ExportData.vue'
import { listTeams } from '../../../teams/frontend/api'

const teams = ref([])
onMounted(async () => {
  // Without the Teams add-on there is no such list, and nothing to say of it.
  teams.value = (await listTeams().catch(() => null))?.teams ?? []
})
</script>
