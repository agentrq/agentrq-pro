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
      <p>{{ all ? '' : 'At least ' }}{{ plural(organizations, 'organization') }} {{ organizations === 1 ? 'is' : 'are' }} on {{ name }}, and it counts for {{ organizations === 1 ? 'it' : 'them' }} at once.</p>
      <template v-if="less.length">
        <ul class="border-y border-line divide-y divide-line">
          <li v-for="l in less" :key="l.key" class="py-2 grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 text-ink">
            <span class="break-words">{{ l.label }}: {{ number(l.from) }} to {{ number(l.to) }}</span>
            <span class="text-quiet tabular-nums">{{ over[l.key] ? `${number(over[l.key])} ${over[l.key] === 1 ? 'has' : 'have'} more` : 'None has more' }}</span>
          </li>
        </ul>
        <p>Nothing is stopped or removed. Whoever has more can add nothing there until they are under the new number.</p>
      </template>
      <p v-for="d in deletes" :key="d.key" data-test="plan-deletes">{{ d.plansAway ? 'Once deleting goes on' : `From ${when} on` }}, every finished task that nobody touched for {{ d.days === 1 ? 'a day' : `${number(d.days)} days` }} is deleted, with its messages and files{{ d.tasks ? `: ${d.all ? 'about' : 'more than'} ${plural(d.tasks, 'task')} now` : '' }}. {{ d.tasks || !d.all ? '' : 'None is that old now. ' }}A deleted task cannot be brought back.</p>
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
import { withClock } from '../../../agentrq/frontend/src/composables/useTimeFormat'
import { CANCEL_BUTTON, DANGER_BUTTON, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { plural } from '../money'

defineProps({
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

const number = (n) => (n === Infinity ? 'unlimited' : n.toLocaleString('en-US'))
// A number of days waits for a day before it deletes anything.
const when = new Date(Date.now() + 24 * 60 * 60 * 1000).toLocaleString('en-US', withClock({ month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }))

const body = ref(null)
onMounted(() => body.value.focus())
</script>
