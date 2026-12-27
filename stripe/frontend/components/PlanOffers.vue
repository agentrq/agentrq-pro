<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The plans an organization can take, by the month or by the year. `label` is
     what the button of one says. -->
<template>
  <div class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="plan-offers" class="text-sm/6 font-bold text-ink">{{ title }}</h2>
      <SegmentedControl v-model="period" :options="periods" aria-labelledby="plan-offers" />
    </div>
    <ul class="border-t border-line">
      <li v-for="o in shown" :key="o.id" data-test="billing-offer" class="py-5 border-b border-line grid gap-x-8 gap-y-4 sm:grid-cols-[minmax(0,1fr)_auto]">
        <div class="min-w-0">
          <h3 class="text-base/7 font-semibold text-ink">{{ o.name }}</h3>
          <p class="text-sm/6 text-quiet text-pretty">{{ o.description }}</p>
          <ul class="mt-3 space-y-1.5">
            <li v-for="f in features(o)" :key="f" class="flex gap-2 text-sm/6 text-ink">
              <svg class="w-4 h-6 shrink-0 text-quiet" fill="none" viewBox="0 0 16 24" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M3 12.5l3.5 3.5L13 8.5" /></svg>
              {{ f }}
            </li>
          </ul>
        </div>
        <div class="sm:w-56 sm:text-right flex flex-col gap-3 sm:items-end">
          <p>
            <span class="text-2xl/8 font-black text-ink tabular-nums">{{ money(yearly ? o.seatYear : o.seatMonth) }}</span>
            <span class="block text-xs/5 text-quiet">per person {{ yearly ? 'a year' : 'a month' }}</span>
            <span v-if="yearly ? yearOff(o) : o.seatYear" class="block text-xs/5 text-quiet">{{ yearly ? yearOff(o) : `or ${money(o.seatYear)} per person a year` }}</span>
          </p>
          <button type="button" data-test="billing-take" :class="PRIMARY_BUTTON" class="w-full sm:w-auto" @click="emit('take', o, period)">{{ label(o) }}</button>
        </div>
      </li>
    </ul>
    <p class="text-xs/5 text-quiet text-pretty"><slot /></p>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import { PRIMARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { money, plural, yearOff } from '../money'

const props = defineProps({
  title: { type: String, required: true },
  offers: { type: Array, required: true },
  label: { type: Function, required: true },
  // What the organization pays now, { id, period }: it is not offered again.
  current: { type: Object, default: null },
})
const emit = defineEmits(['take'])

const period = ref('month')
const yearly = computed(() => period.value === 'year')
const shown = computed(() => props.offers.filter((o) => !(props.current && o.id === props.current.id && period.value === props.current.period)))
// Said once at the switch where it is the same for every plan.
const periods = computed(() => {
  const off = new Set(props.offers.map(yearOff))
  const same = off.size === 1 ? [...off][0] : ''
  return [{ value: 'month', label: 'Monthly' }, { value: 'year', label: same ? `Yearly, ${same}` : 'Yearly' }]
})
// From the plan's own limit; without one, tasks are not deleted by age.
const kept = (o) => `Finished tasks are kept ${o.keptDays ? `for ${plural(o.keptDays, 'day')}` : 'as long as you subscribe'}`
const features = (o) => {
  const agent = yearly.value ? o.agentYear : o.agentMonth
  return [`${plural(o.agentsIncluded, 'active agent')} per person`, ...(agent ? [`More agents for ${money(agent)} ${yearly.value ? 'a year' : 'a month'} each`] : []), kept(o)]
}
</script>
