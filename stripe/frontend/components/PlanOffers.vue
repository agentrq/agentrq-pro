<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The plans an organization can take, by the month or by the year. `label` is
     what the button of one says. With `pays`, which says what is paid first and
     when, the number of seats is chosen here too, and nobody goes on without
     having ticked that they agree. -->
<template>
  <section aria-labelledby="plan-offers" class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="plan-offers" class="text-sm/6 font-bold text-ink">{{ title }}</h2>
      <SegmentedControl v-if="periods.length > 1" v-model="period" :options="periods" aria-labelledby="plan-offers" />
    </div>
    <div v-if="pays" class="flex flex-wrap items-center gap-x-3 gap-y-1.5">
      <label for="billing-start-seats" class="text-sm/6 font-semibold text-ink">Seats</label>
      <NumberField id="billing-start-seats" v-model="typed" :invalid="wrong" described-by="billing-start-help" />
      <!-- In one place, so that nothing moves while they type. -->
      <!-- Said for every number, so that nothing moves while they type. -->
      <p v-if="invited" data-test="billing-start-invited" aria-live="polite" class="order-last basis-full text-sm/6 text-pretty" :class="count < seats + invited ? 'text-amber-800 dark:text-amber-200' : 'text-quiet'">{{ joinSays({ people: seats, invited }, count) }}</p>
      <p id="billing-start-help" data-test="billing-start-help" aria-live="polite" class="basis-full sm:basis-64 sm:flex-1 text-xs/5 text-pretty" :class="wrong ? 'text-red-600 dark:text-red-400' : 'text-quiet'">{{ wrong ? wrongNumber(seats, most) : `One for each user. You are ${plural(seats, 'person', 'people')} now, and can add seats later.` }}</p>
    </div>
    <p data-test="billing-own-agents" class="text-xs/5 text-quiet text-pretty">You connect your own agents, such as Claude Code or Codex; AgentRQ doesn’t include any.</p>
    <p v-if="discounts" data-test="billing-before-discounts" class="text-xs/5 text-quiet text-pretty">All amounts below are before discounts.{{ pays ? ' You can enter a promotion code on Stripe’s page, which shows what you pay with it.' : '' }}</p>
    <ul v-if="shown.length" class="border-t border-line">
      <li v-for="o in shown" :key="o.id" data-test="billing-offer" class="py-5 border-b border-line grid gap-x-8 gap-y-4 sm:grid-cols-[minmax(0,1fr)_auto]">
        <div class="min-w-0">
          <h3 class="text-base/7 font-semibold text-ink break-words">{{ o.name }}</h3>
          <p v-if="o.description" class="text-sm/6 text-quiet text-pretty break-words">{{ o.description }}</p>
          <ul class="mt-3 space-y-1.5">
            <li v-for="f in features(o, period, count)" :key="f" class="flex gap-2 text-sm/6 text-ink">
              <svg class="w-4 h-6 shrink-0 text-quiet" fill="none" viewBox="0 0 16 24" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M3 12.5l3.5 3.5L13 8.5" /></svg>
              {{ f }}
            </li>
          </ul>
        </div>
        <div class="sm:w-56 sm:text-right flex flex-col gap-3 sm:items-end">
          <p>
            <span class="text-2xl/8 font-black text-ink tabular-nums">{{ money(seatPrice(o, period)) }}</span>
            <span class="block text-xs/5 text-quiet">per user {{ each(period) }}</span>
            <span v-if="pays || count > 1" data-test="billing-total" class="block text-sm/6 text-ink tabular-nums">{{ money(count * seatPrice(o, period)) }} {{ each(period) }} for {{ plural(count, 'seat') }}</span>
            <span v-if="other(o)" class="block text-xs/5 text-quiet">{{ other(o) }}</span>
          </p>
          <button v-if="!pays" type="button" data-test="billing-take" :class="PRIMARY_BUTTON" class="w-full sm:w-auto" :disabled="busy" @click="emit('take', o, period, count)">{{ label(o, period) }}</button>
        </div>
        <div v-if="pays" class="sm:col-span-2 space-y-3">
          <!-- All that has to be known before the order, in one place. -->
          <dl :id="`billing-pays-${o.id}`" data-test="billing-pays" class="grid grid-cols-[5.25rem_minmax(0,1fr)] gap-x-3 sm:gap-x-4 gap-y-1.5 text-xs/5 text-ink">
            <template v-for="[name, says, cost] in pays(o, period, count)" :key="name">
              <dt class="text-quiet">{{ name }}</dt>
              <dd class="text-pretty" :class="cost && 'font-semibold'">{{ says }}</dd>
            </template>
          </dl>
          <div class="flex flex-col sm:flex-row sm:items-end gap-x-8 gap-y-3">
            <div class="flex-1 min-w-0">
              <label v-for="a in agreements" :key="a" class="flex items-start gap-3 py-2.5 sm:py-1 text-sm/6 text-ink cursor-pointer">
                <input v-model="ticked" type="checkbox" :value="`${a} ${o.id}`" :data-test="a === 'renewal' ? 'billing-agree-renewal' : 'billing-agree-terms'" class="mt-1 w-4 h-4 shrink-0 accent-black dark:accent-white" />
                <span class="min-w-0 text-pretty break-words">
                  <template v-if="a === 'renewal'">{{ renewals[period] }}</template>
                  <template v-else>I agree to the <a :href="terms.url" target="_blank" rel="noopener" class="font-semibold underline">Terms of Service</a> ({{ terms.version }}). {{ refunds }}</template>
                </span>
              </label>
            </div>
            <button type="button" data-test="billing-take" :class="PRIMARY_BUTTON" class="w-full sm:w-auto shrink-0" :disabled="busy || !chosen || !agreed(o)" :aria-describedby="`billing-pays-${o.id}`" @click="emit('take', o, period, count)">{{ label(o, period) }}</button>
          </div>
        </div>
      </li>
    </ul>
    <p v-else data-test="billing-only" class="py-5 border-y border-line text-sm/6 text-quiet">You have the only plan that is sold {{ by(period) }}.</p>
    <p class="text-xs/5 text-quiet text-pretty"><slot /></p>
  </section>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import { PRIMARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { by, each, features, joinSays, whole, wrongNumber } from '../billing'
import { agentPrice, money, plural, seatPrice, yearOff } from '../money'

const props = defineProps({
  title: { type: String, required: true },
  offers: { type: Array, required: true },
  label: { type: Function, required: true },
  // What the organization pays now, { id, period }: it is not offered again.
  current: { type: Object, default: null },
  // As many as are paid for; with pays the fewest, and most the most.
  seats: { type: Number, default: 1 },
  most: { type: Number, default: 1 },
  // How many are invited, with pays.
  invited: { type: Number, default: 0 },
  pays: { type: Function, default: null },
  // Those to accept, { url, version }; null for none.
  terms: { type: Object, default: null },
  // What is said with them of getting money back: the server keeps it as shown.
  refunds: { type: String, default: '' },
  // What the second box says, by the period; kept as shown too.
  renewals: { type: Object, default: () => ({}) },
  busy: Boolean,
  // Whether they may pay less than is shown here: with a code, or a discount they have.
  discounts: Boolean,
  // The period that is shown first, of an address: anything, or none.
  start: { type: String, default: '' },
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
// What the person picked, while it is still sold; else the one they pay by.
const picked = ref(props.start)
const period = computed({
  get: () => {
    const all = periods.value.map((p) => p.value)
    return [picked.value, props.current?.period].find((p) => all.includes(p)) ?? all[0]
  },
  set: (p) => { picked.value = p },
})
const shown = computed(() => takes(period.value))

// null for what cannot be had: the last number that could is shown on.
const typed = ref(String(props.seats))
const chosen = computed(() => whole(typed.value, props.seats, props.most))
// Not while they have only emptied it to type another.
const wrong = computed(() => !chosen.value && !!typed.value.trim())
const kept = ref(props.seats)
watch(chosen, (n) => { if (n) kept.value = n })
// Somebody joined meanwhile.
watch(() => props.seats, (n) => {
  if (!chosen.value) typed.value = String(n)
})
const count = computed(() => (props.pays ? Math.max(kept.value, props.seats) : props.seats))

// What has to be ticked. The ticks are for the exact order that stood there:
// whatever of it changes, also to the same amount or back, clears them all.
const agreements = computed(() => (props.terms ? ['terms', 'renewal'] : ['renewal']))
const ticked = ref([])
const order = computed(() => JSON.stringify([
  period.value, count.value, props.terms, props.refunds, props.renewals[period.value],
  shown.value.map((o) => [o.id, o.name, seatPrice(o, period.value), agentPrice(o, period.value), props.pays?.(o, period.value, count.value)]),
]))
watch(order, () => { ticked.value = [] }, { flush: 'sync' })
const agreed = (o) => agreements.value.every((a) => ticked.value.includes(`${a} ${o.id}`))

// The price of the other period, or what the year saves.
const other = (o) => (period.value === 'year' ? yearOff(o) : o.seatYear && `or ${money(o.seatYear)} per user a year`)
</script>
