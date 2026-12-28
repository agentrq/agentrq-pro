<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The account's machines, in the question before somebody is removed: those
     that can renew themselves, each of which can be told to ask first, and a
     sentence on those that will wait for the account's person, the ticked
     ones among them. -->
<template>
  <div v-if="choosable.length" data-test="removal-renewed" class="space-y-1">
    <p v-if="renewed.length">{{ renewedSaid }}</p>
    <ul class="max-h-44 overflow-y-auto">
      <li v-for="m in choosable" :key="m.id">
        <label class="flex items-center gap-3 py-1 pointer-coarse:min-h-11 cursor-pointer">
          <span class="min-w-0 flex-1 truncate text-gray-900 dark:text-zinc-100" :title="labelOf(m)">{{ labelOf(m) }}</span>
          <input v-model="ask" type="checkbox" :value="m.id" :aria-label="`Ask first: ${labelOf(m)}`" class="shrink-0 rounded-sm border-gray-300 dark:border-zinc-600" />
          <span class="shrink-0 text-[13px]" aria-hidden="true">Ask first</span>
        </label>
      </li>
    </ul>
  </div>
  <p v-if="waiting.length" data-test="removal-waiting" class="break-words">{{ waitingSaid }}{{ outdatedSaid }}</p>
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
// Two of one name are told apart by their host names, and where those are the
// same too, by the end of their ids.
const alike = (m, by) => props.machines.filter((other) => by(other) === by(m)).length > 1
const withHost = (m) => (alike(m, nameOf) && m.hostname && m.hostname !== nameOf(m) ? `${nameOf(m)} · ${m.hostname}` : nameOf(m))
const labelOf = (m) => (alike(m, withHost) ? `${withHost(m)} · ${m.id.slice(-4)}` : withHost(m))

const choosable = computed(() => props.machines.filter((m) => !m.willNeedConfirmation))
const renewed = computed(() => choosable.value.filter((m) => !ask.value.includes(m.id)))
const waiting = computed(() => [
  ...props.machines.filter((m) => m.willNeedConfirmation),
  ...choosable.value.filter((m) => ask.value.includes(m.id)),
])

const renewedSaid = computed(() => {
  if (renewed.value.length < choosable.value.length) return 'Machines not ticked get a new login by themselves. If you know one of them is switched off, tick Ask first: somebody may be using its login.'
  return choosable.value.length === 1
    ? 'This machine gets a new login by itself. If you know it is switched off, tick Ask first: somebody may be using its login.'
    : 'These machines get a new login by themselves. If you know one of them is switched off, tick Ask first: somebody may be using its login.'
})

// A few by name, so that the question stays short.
const listed = (machines) => {
  const names = machines.map(labelOf)
  const more = names.length > SHOWN ? `${names.length - SHOWN} more` : names.pop()
  return names.length ? `${names.slice(0, SHOWN).join(', ')} and ${more}` : more
}

const waitingSaid = computed(() => {
  const one = waiting.value.length === 1
  const all = listed(waiting.value)
  // "Theirs" only after the sentence that says what the others get.
  const what = renewed.value.length ? (one ? 'its own' : 'theirs') : 'a new login'
  const who = props.owner ? `${props.owner} confirms` : 'you confirm'
  return `${all} ${one ? 'gets' : 'get'} ${what} when ${who} ${one ? 'it on its' : 'them on their'} page under Machines.`
})

// An older agentrqd cannot keep a new login, confirmed or not.
const outdatedSaid = computed(() => {
  const outdated = props.machines.filter((m) => m.needsUpdate)
  return outdated.length ? ` ${listed(outdated)} ${outdated.length === 1 ? 'needs' : 'need'} an agentrqd update first.` : ''
})
</script>
