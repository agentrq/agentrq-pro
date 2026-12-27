<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- A field for an amount in US dollars, as NumberField is for a whole number:
     a phone's keyboard has a decimal point here. The value stays the text that
     was typed. -->
<template>
  <div class="flex flex-wrap items-center gap-x-3">
    <input v-bind="$attrs" v-model="value" type="text" inputmode="decimal" autocomplete="off" placeholder="Not sold"
      :aria-invalid="invalid || undefined" :aria-describedby="[describedBy, unitId].filter(Boolean).join(' ')"
      :class="fieldClass(invalid)" class="max-w-28 tabular-nums placeholder:text-quiet!" />
    <span :id="unitId" class="text-sm text-quiet">US dollars {{ each }}</span>
  </div>
</template>

<script setup>
import { useId } from 'vue'
import { fieldClass } from '../../../agentrq/frontend/src/utils/formStyles'

defineOptions({ inheritAttrs: false })
const value = defineModel({ type: String, default: '' })
defineProps({
  // How often it is paid, as 'a month'.
  each: { type: String, required: true },
  invalid: Boolean,
  describedBy: { type: String, default: '' },
})
const unitId = `unit-${useId()}`
</script>
