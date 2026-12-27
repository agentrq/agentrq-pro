<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The plans an organization can take, by the month or by the year. `label` is
     what the button of one says. -->
<template>
  <section aria-labelledby="plan-offers" class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="plan-offers" class="text-sm/6 font-bold text-ink">{{ title }}</h2>
      <SegmentedControl v-if="periods.length > 1" v-model="period" :options="periods" aria-labelledby="plan-offers" />
    </div>
    <ul v-if="shown.length" class="border-t border-line">
      <li v-for="o in shown" :key="o.id" data-test="billing-offer" class="py-5 border-b border-line grid gap-x-8 gap-y-4 sm:grid-cols-[minmax(0,1fr)_auto]">
        <div class="min-w-0">
          <h3 class="text-base/7 font-semibold text-ink break-words">{{ o.name }}</h3>
          <p v-if="o.description" class="text-sm/6 text-quiet text-pretty break-words">{{ o.description }}</p>
          <ul class="mt-3 space-y-1.5">
            <li v-for="f in features(o)" :key="f" class="flex gap-2 text-sm/6 text-ink">
              <svg class="w-4 h-6 shrink-0 text-quiet" fill="none" viewBox="0 0 16 24" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M3 12.5l3.5 3.5L13 8.5" /></svg>
              {{ f }}
            </li>
          </ul>
        </div>
        <div class="sm:w-56 sm:text-right flex flex-col gap-3 sm:items-end">
          <p>
            <span class="text-2xl/8 font-black text-ink tabular-nums">{{ money(seatPrice(o, period)) }}</span>
            <span class="block text-xs/5 text-quiet">per person {{ each(period) }}</span>
            <span v-if="people > 1" class="block text-xs/5 text-quiet">{{ money(people * seatPrice(o, period)) }} {{ each(period) }} for your {{ plural(people, 'person', 'people') }}</span>
            <span v-if="other(o)" class="block text-xs/5 text-quiet">{{ other(o) }}</span>
          </p>
          <button type="button" data-test="billing-take" :class="PRIMARY_BUTTON" class="w-full sm:w-auto" :disabled="busy" @click="emit('take', o, period)">{{ label(o, period) }}</button>
        </div>
      </li>
    </ul>
    <p v-else data-test="billing-only" class="py-5 border-y border-line text-sm/6 text-quiet">You have the only plan that is sold {{ by(period) }}.</p>
    <p class="text-xs/5 text-quiet text-pretty"><slot /></p>
  </section>
</template>

<script setup>
import { computed, ref } from 'vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import { PRIMARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { by, each, mostExtra } from '../billing'
import { agentPrice, money, plural, seatPrice, yearOff } from '../money'

const props = defineProps({
  title: { type: String, required: true },
  offers: { type: Array, required: true },
  label: { type: Function, required: true },
  // What the organization pays now, { id, period }: it is not offered again.
  current: { type: Object, default: null },
  // Everybody in the organization is paid for.
  people: { type: Number, default: 1 },
  busy: Boolean,
})
const emit = defineEmits(['take'])

const NAMES = { month: 'Monthly', year: 'Yearly' }
const sold = (p) => props.offers.filter((o) => seatPrice(o, p))
const takes = (p) => sold(p).filter((o) => o.id !== props.current?.id || p !== props.current.period)

// Said once at the switch where it is the same for every plan.
const periods = computed(() => {
  const off = new Set(props.offers.map(yearOff))
  const same = off.size === 1 ? [...off][0] : ''
  return Object.keys(NAMES).filter((p) => sold(p).length).map((p) => ({ value: p, label: p === 'year' && same ? `${NAMES[p]}, ${same}` : NAMES[p] }))
})
// What the person picked, while it is still sold; else the first with something
// to take, or the only one there is.
const picked = ref('')
const period = computed({
  get: () => {
    const all = periods.value.map((p) => p.value)
    return all.includes(picked.value) ? picked.value : (all.find((p) => takes(p).length) ?? all[0])
  },
  set: (p) => { picked.value = p },
})
const shown = computed(() => takes(period.value))

// The price of the other period, or what the year saves.
const other = (o) => (period.value === 'year' ? yearOff(o) : o.seatYear && `or ${money(o.seatYear)} per person a year`)
const features = (o) => {
  const sells = mostExtra(o, period.value, 1)
  return [`${plural(o.agentsIncluded, 'active agent')} per person`, ...(sells ? [`More agents for ${money(agentPrice(o, period.value))} ${each(period.value)} each`] : [])]
}
</script>
