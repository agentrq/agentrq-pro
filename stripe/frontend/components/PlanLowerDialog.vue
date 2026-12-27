<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Asks before numbers of a plan that organizations have are lowered: whom it
     concerns, and what is deleted, with a copy of the plan as the way out. -->
<template>
  <ModalShell show wide :danger="!!deletes.length" :title="`Lower the limits of ${name}?`" @close="emit('close')">
    <div ref="body" tabindex="-1" data-test="plan-lower" class="space-y-3 text-sm/6 text-quiet text-pretty outline-none">
      <p v-if="organizations">{{ all ? '' : 'At least ' }}{{ plural(organizations, 'organization') }} {{ organizations === 1 ? 'is' : 'are' }} on {{ name }}, and it counts for {{ organizations === 1 ? 'it' : 'them' }} at once.</p>
      <p v-else>The organizations on {{ name }} could not all be counted. It counts for every one of them at once.</p>
      <template v-if="less.length">
        <ul class="border-y border-line divide-y divide-line">
          <li v-for="l in less" :key="l.key" class="py-2 grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 text-ink">
            <span class="break-words">{{ l.label }}: {{ l.from }} to {{ l.to }}</span>
            <span class="text-quiet tabular-nums">{{ more(over[l.key]) }}</span>
          </li>
        </ul>
        <p>Nothing is stopped or removed. Whoever has more can add nothing there until they are under the new number.</p>
      </template>
      <p v-for="d in deletes" :key="d.key" data-test="plan-deletes">{{ deletesFrom(d.plansAway ? 'Once deleting goes on' : when, d.days) }}{{ d.tasks ? `: ${d.all ? 'about' : 'more than'} ${plural(d.tasks, 'task')} now` : '' }}. {{ d.tasks || d.plansAway ? '' : d.all ? 'None is that old now. ' : 'How many they are now could not be counted. ' }}A deleted task cannot be brought back.</p>
      <p v-if="copies">To let {{ organizations === 1 ? 'it' : 'them' }} keep what {{ organizations === 1 ? 'it has' : 'they have' }}, copy the plan with the new numbers, and take this one off sale.</p>
    </div>
    <template #footer>
      <button type="button" :class="CANCEL_BUTTON" @click="emit('close')">Cancel</button>
      <button v-if="copies" type="button" data-test="plan-lower-copy" :class="SECONDARY_BUTTON" @click="emit('copy')">Copy plan instead</button>
      <button type="button" data-test="plan-lower-confirm" :class="deletes.length ? DANGER_BUTTON : PRIMARY_BUTTON" @click="emit('confirm')">{{ deletes.length ? 'Save and delete' : 'Lower for all' }}</button>
    </template>
  </ModalShell>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import { CANCEL_BUTTON, DANGER_BUTTON, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { plural } from '../money'
import { deletesFrom, fromTomorrow } from '../plans'

const props = defineProps({
  name: { type: String, required: true },
  // How many are on it, and how many of them have more than each new number, by
  // its key; all is whether they were all counted.
  organizations: { type: Number, required: true },
  over: { type: Object, required: true },
  all: Boolean,
  // [{ key, label, from, to }]
  less: { type: Array, required: true },
  // [{ key, days, tasks, all, plansAway }]
  deletes: { type: Array, required: true },
  // Whether it can be copied: Free cannot.
  copies: Boolean,
})
const emit = defineEmits(['close', 'copy', 'confirm'])

/** How many have more, of those that were counted. */
function more(n) {
  if (!n) return props.all ? 'None has more' : 'Not all counted'
  return `${props.all ? '' : 'At least '}${n.toLocaleString('en-US')} ${n === 1 ? 'has' : 'have'} more`
}
const when = fromTomorrow()

const body = ref(null)
onMounted(() => body.value.focus())
</script>
