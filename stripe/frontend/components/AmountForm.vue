<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- How many there are to be of something that is paid for each: seats, or extra
     agents. Asks with a number that can be had, and is another than now. -->
<template>
  <form class="flex flex-col gap-2" @submit.prevent="ask">
    <!-- As high as the one beside it, so that the fields stand in one line. What
         is wrong is said in the same place, so that nothing moves. -->
    <div class="flex-1">
      <label :for="id" class="block text-sm/6 font-semibold text-ink">{{ label }}</label>
      <p v-if="wrong" :id="`${id}-help`" role="alert" :data-test="`${id}-error`" class="text-xs/5 text-red-600 dark:text-red-400 text-pretty">{{ wrong }}</p>
      <p v-else :id="`${id}-help`" class="text-xs/5 text-quiet text-pretty"><slot /></p>
    </div>
    <div class="flex flex-wrap items-center gap-3">
      <NumberField :id="id" v-model="typed" :unit="unit" :invalid="!!wrong" :described-by="`${id}-help`" />
      <button type="submit" :data-test="`${id}-save`" :class="PRIMARY_BUTTON" :disabled="busy || typed.trim() === String(now)">Change</button>
    </div>
  </form>
</template>

<script setup>
import { ref, watch } from 'vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import { PRIMARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { whole, wrongNumber } from '../billing'

const props = defineProps({
  id: { type: String, required: true },
  label: { type: String, required: true },
  unit: { type: String, required: true },
  now: { type: Number, required: true },
  least: { type: Number, default: 0 },
  most: { type: Number, required: true },
  // Why it cannot be less than least, where that needs saying.
  why: { type: String, default: '' },
  busy: Boolean,
})
const emit = defineEmits(['ask'])

const typed = ref(String(props.now))
const wrong = ref('')
// What they are typing stays when the page is read anew, unless it is another
// number by then.
watch(() => props.now, (now) => {
  typed.value = String(now)
  wrong.value = ''
})

function ask() {
  const n = whole(typed.value, props.least, props.most)
  const less = whole(typed.value, 0, props.least - 1) !== null
  wrong.value = n === null ? [wrongNumber(props.least, props.most), less && props.why].filter(Boolean).join(' ') : ''
  if (n !== null && n !== props.now) emit('ask', n)
}
</script>
