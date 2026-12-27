<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- What each plan says of one limit, beside or under the field of the system
     default. A column each where there is room for them, under a PlanNames;
     else every cell says whose it is, and they wrap. -->
<template>
  <dl class="grid gap-x-4 gap-y-2 grid-cols-[repeat(auto-fill,minmax(7.5rem,1fr))] @min-[64rem]/settings:grid-cols-[repeat(var(--plans),minmax(0,9rem))]" :style="{ '--plans': plans.length }">
    <div v-for="p in plans" :key="p.id" data-test="plan-limit" class="min-w-0">
      <dt class="text-xs/5 text-quiet truncate @min-[64rem]/settings:sr-only" :title="p.name">{{ p.name }}</dt>
      <dd class="text-sm/6 tabular-nums break-words" :class="own(p) ? 'text-ink' : 'text-quiet'">{{ says(p) }}</dd>
    </div>
  </dl>
</template>

<script setup>
import { planSays } from '../plans'

const props = defineProps({
  plans: { type: Array, required: true },
  // The limit's row on the page.
  limit: { type: Object, required: true },
})
const says = (p) => planSays(p, props.limit)
const own = (p) => says(p) !== planSays({ limits: [] }, props.limit)
</script>
