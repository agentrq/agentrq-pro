<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- A limit of a plan: the system default, none at all, or a number of its own. -->
<template>
  <div class="flex flex-wrap items-center gap-x-4 gap-y-2">
    <SegmentedControl :model-value="how" :options="options" :aria-label="limit.label" @update:model-value="pick" />
    <NumberField v-if="how === 'number'" :id="id" v-model="number" :unit="limit.unit" :invalid="invalid" :described-by="describedBy" @input="emit('edited')" />
  </div>
</template>

<script setup>
import { computed, nextTick } from 'vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'

const props = defineProps({
  id: { type: String, required: true },
  limit: { type: Object, required: true },
  invalid: Boolean,
  describedBy: { type: String, default: '' },
})
// 'default', 'unlimited' or 'number', and the number as it is typed.
const how = defineModel('how', { type: String, required: true })
const number = defineModel('number', { type: String, required: true })
const emit = defineEmits(['edited'])

// The row's label goes to what is there: the number, or else the choice that is
// made, as a click on the label picks what it goes to.
const options = computed(() => [['default', 'Default'], ['unlimited', 'Unlimited'], ['number', 'Number']]
  .map(([value, label]) => ({ value, label, id: value === how.value && value !== 'number' ? props.id : undefined })))

async function pick(value) {
  how.value = value
  emit('edited')
  if (value !== 'number') return
  await nextTick()
  document.getElementById(props.id).focus()
}
</script>
