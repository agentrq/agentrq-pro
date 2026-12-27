<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Billing, a tab of the account's settings: the organization's plan with what
     it costs, and the plans it can subscribe to. Paying, the card and the
     invoices are on Stripe's own pages. -->
<template>
  <div data-test="settings-billing" class="space-y-8 animate-in fade-in slide-in-from-bottom-2 duration-300">
    <LoadingState v-if="!billing" class="py-20" />
    <template v-else>
      <section aria-labelledby="billing-plan" class="space-y-4">
        <div v-if="billing.notice" role="alert" data-test="billing-notice"
          class="p-3 rounded-sm bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 flex flex-col sm:flex-row sm:items-center gap-3">
          <p class="flex-1 text-xs/5 text-red-700 dark:text-red-300">{{ billing.notice }}</p>
          <button type="button" :class="SECONDARY_BUTTON" class="shrink-0">Update the card</button>
        </div>

        <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
          <div class="min-w-0">
            <h2 id="billing-plan" class="text-base/7 font-semibold text-ink">{{ billing.plan ? `${billing.plan.name} plan` : 'No plan yet' }}</h2>
            <p class="text-sm/6 text-quiet text-pretty">{{ billing.says }}</p>
          </div>
          <button v-if="billing.paid" type="button" :class="SECONDARY_BUTTON" class="shrink-0">Card and invoices</button>
        </div>

        <dl v-if="billing.lines" class="border-t border-line">
          <div v-for="l in billing.lines" :key="l.label" class="py-3 border-b border-line grid gap-x-6 sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
            <dt class="text-sm/6 text-quiet">{{ l.label }}</dt>
            <dd class="text-sm/6 text-ink tabular-nums">{{ l.value }}</dd>
          </div>
        </dl>
      </section>

      <section v-if="billing.paid" aria-labelledby="billing-agents" class="space-y-3">
        <div>
          <h2 id="billing-agents" class="text-sm/6 font-bold text-ink">Extra agents</h2>
          <p class="text-xs/5 text-quiet text-pretty">Each is {{ money(billing.agentPrice) }} {{ every }}. More count at once, and you pay for the rest of this period. Fewer count from the next payment on.</p>
        </div>
        <div class="flex flex-wrap items-center gap-3">
          <NumberField id="billing-extra" v-model="extra" aria-label="Extra agents" unit="agents" />
          <button type="button" :class="PRIMARY_BUTTON" :disabled="extra === String(billing.extraAgents)">Save</button>
        </div>
      </section>

      <section v-if="billing.offers?.length" aria-labelledby="billing-offers" class="space-y-5">
        <div class="flex flex-wrap items-end justify-between gap-3">
          <h2 id="billing-offers" class="text-sm/6 font-bold text-ink">{{ billing.plan ? 'Change to' : 'Choose a plan' }}</h2>
          <SegmentedControl v-model="period" :options="PERIODS" aria-labelledby="billing-offers" />
        </div>
        <ul class="border-t border-line">
          <li v-for="o in billing.offers" :key="o.id" data-test="billing-offer" class="py-5 border-b border-line grid gap-x-8 gap-y-4 sm:grid-cols-[minmax(0,1fr)_auto]">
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
                <span class="text-2xl/8 font-black text-ink tabular-nums">{{ money(price(o)) }}</span>
                <span class="block text-xs/5 text-quiet">for each person {{ period === 'year' ? 'a year' : 'a month' }}</span>
                <span class="block text-xs/5 text-quiet">{{ saved(o) }}</span>
              </p>
              <button type="button" :class="PRIMARY_BUTTON" class="w-full sm:w-auto">{{ billing.trialUsed || !o.trialDays ? `Subscribe to ${o.name}` : `Try it for ${o.trialDays} days` }}</button>
            </div>
          </li>
        </ul>
        <p class="text-xs/5 text-quiet text-pretty">You pay on Stripe's page, which shows any tax before you confirm. You can cancel at any time.</p>
      </section>
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import { PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchBilling } from '../api'
import { money, plural } from '../money'

const PERIODS = [{ value: 'month', label: 'Monthly' }, { value: 'year', label: 'Yearly' }]
const billing = ref(null)
const period = ref('month')
const extra = ref('')

const every = computed(() => (billing.value.period === 'year' ? 'a year' : 'a month'))
const price = (o) => (period.value === 'year' ? o.seatYear : o.seatMonth)
const saved = (o) => {
  const less = o.seatMonth * 12 - o.seatYear
  if (less <= 0) return ''
  return period.value === 'year' ? `${money(less)} less than by the month` : `or ${money(o.seatYear)} a year`
}
const features = (o) => [
  `${plural(o.agentsIncluded, 'active agent')} for each person`,
  `More agents for ${money(period.value === 'year' ? o.agentYear : o.agentMonth)} ${period.value === 'year' ? 'a year' : 'a month'} each`,
  ...o.limits,
]

onMounted(async () => {
  billing.value = await fetchBilling()
  extra.value = String(billing.value.extraAgents ?? '')
})
</script>
