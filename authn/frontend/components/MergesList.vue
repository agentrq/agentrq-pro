<!--
  Copyright 2027 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- What the move of everything merges, and what it leaves as two and why, as
     the person reads it before they confirm. -->
<template>
  <div v-if="merges.length" data-test="move-everything-merges">
    <p>
      <span class="text-black dark:text-white font-semibold">{{ amount(whole.length, 'workspace') }} {{ whole.length === 1 ? 'is' : 'are' }} merged</span>
      with the one of the same name there. What both have, such as tasks, memories and skills, is then in one workspace, with the settings of yours from here.
      If both have a Slack channel or Git Sync, that of the one there ends.
      <span class="text-black dark:text-white font-semibold">This can’t be undone.</span>
    </p>
    <ul class="mt-1 list-disc pl-5 max-h-48 overflow-y-auto space-y-1" tabindex="0" aria-label="Workspaces that are merged">
      <li v-for="m in whole" :key="m.workspaceId" data-test="move-everything-merge" class="break-words">
        <span class="font-semibold text-black dark:text-white">{{ m.name }}</span>
        <p v-for="says in wordsOn(m)" :key="says">{{ says }}</p>
        <ul v-if="forksOf(m).length" class="list-disc pl-5" :aria-label="`Forks of ${m.name}`">
          <li v-for="f in forksOf(m)" :key="f.workspaceId" data-test="move-everything-merge-fork">
            Fork <span class="font-semibold text-black dark:text-white">{{ f.name }}</span>
            <p v-for="says in wordsOn(f)" :key="says">{{ says }}</p>
          </li>
        </ul>
      </li>
    </ul>
  </div>
  <div v-if="apart.length" data-test="move-everything-apart">
    <p>Not merged, so you have both there:</p>
    <ul class="mt-1 list-disc pl-5 max-h-40 overflow-y-auto" tabindex="0" aria-label="Workspaces that are not merged">
      <li v-for="(k, i) in apart" :key="i" class="break-words"><span class="font-semibold text-black dark:text-white">{{ k.name }}</span>: {{ k.why }}<template v-if="k.otherName"> The one there becomes an ordinary workspace called <span class="font-semibold text-black dark:text-white">{{ k.otherName }}</span>.</template></li>
    </ul>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { amount } from '../words'

// As the server lists them: [{ workspaceId, name, forkOfId?, allowsAll, says }]
// and [{ name, why, otherName? }].
const props = defineProps({ merges: { type: Array, required: true }, apart: { type: Array, required: true } })

const whole = computed(() => props.merges.filter((m) => !m.forkOfId))
const forksOf = (m) => props.merges.filter((f) => f.forkOfId === m.workspaceId)

const ALLOWS_ALL = 'Its agent runs commands without asking that the one there asks for. From then on it does so for the tasks of both.'
const wordsOn = (m) => [...(m.allowsAll ? [ALLOWS_ALL] : []), ...m.says]
</script>
