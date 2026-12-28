<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The account's machines, in the question before somebody is removed: those
     that renew themselves, each of which can be told to ask first, and those
     that will wait for the account's person. -->
<template>
  <div v-if="renewed.length" data-test="removal-renewed" class="space-y-1">
    <p>{{ renewedSaid }}</p>
    <ul class="max-h-44 overflow-y-auto">
      <li v-for="m in renewed" :key="m.id">
        <label class="flex items-center gap-3 py-1 pointer-coarse:min-h-11 cursor-pointer">
          <span class="min-w-0 flex-1 truncate text-gray-900 dark:text-zinc-100" :title="nameOf(m)">{{ nameOf(m) }}</span>
          <input v-model="ask" type="checkbox" :value="m.id" :aria-label="`Ask first: ${nameOf(m)}`" class="shrink-0 rounded-sm border-gray-300 dark:border-zinc-600" />
          <span class="shrink-0 text-[13px]" aria-hidden="true">Ask first</span>
        </label>
      </li>
    </ul>
  </div>
  <p v-if="waiting.length" data-test="removal-waiting" class="break-words">{{ waitingSaid }}</p>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  // As the server lists them.
  machines: { type: Array, required: true },
  // Who confirms a machine, where that is not the person reading.
  owner: { type: String, default: '' },
})
// The ids of those to ask first.
const ask = defineModel('ask', { type: Array, default: () => [] })

const SHOWN = 3
const nameOf = (m) => m.name || m.hostname
const renewed = computed(() => props.machines.filter((m) => !m.willNeedConfirmation))
const waiting = computed(() => props.machines.filter((m) => m.willNeedConfirmation))

const renewedSaid = computed(() => (renewed.value.length === 1
  ? 'This machine gets a new login by itself. If it is really switched off right now, tick Ask first.'
  : 'These machines get a new login by themselves. If one of them is really switched off right now, tick Ask first.'))

// A few by name, so that the question stays short.
const waitingSaid = computed(() => {
  const names = waiting.value.map(nameOf)
  const one = names.length === 1
  const more = names.length > SHOWN ? `${names.length - SHOWN} more` : names.pop()
  const all = names.length ? `${names.slice(0, SHOWN).join(', ')} and ${more}` : more
  // "Theirs" only after the sentence that says what the others get.
  const what = renewed.value.length ? (one ? 'its own' : 'theirs') : 'a new login'
  const who = props.owner ? `${props.owner} confirms` : 'you confirm'
  return `${all} ${one ? 'gets' : 'get'} ${what} when ${who} ${one ? 'it on its' : 'them on their'} page under Machines.`
})
</script>
