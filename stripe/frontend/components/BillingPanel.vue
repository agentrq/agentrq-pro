<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Billing, a tab of the account's settings: the organization's plan with what
     it costs, and the plans it can take. Paying, the card and the invoices are
     on Stripe's own pages. -->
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
        <div v-else-if="billing.news" role="status" data-test="billing-news" class="p-3 rounded-sm bg-gray-50 dark:bg-zinc-800/50 border border-line flex items-start gap-2.5">
          <svg v-if="billing.plan" class="w-4 h-5 shrink-0 text-emerald-700 dark:text-emerald-400" fill="none" viewBox="0 0 16 20" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M3 10.5l3.5 3.5L13 6.5" /></svg>
          <p class="flex-1 text-xs/5 text-ink text-pretty">{{ billing.news }}</p>
        </div>

        <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
          <div class="min-w-0">
            <h2 id="billing-plan" class="text-base/7 font-semibold text-ink">{{ billing.plan ? `${billing.plan.name} plan` : billing.waiting ? 'Almost there' : 'No plan yet' }}</h2>
            <p class="text-sm/6 text-quiet text-pretty">{{ billing.says }}</p>
          </div>
          <button v-if="billing.paid" type="button" :class="SECONDARY_BUTTON" class="shrink-0">Card and invoices</button>
        </div>

        <dl v-if="billing.lines" class="border-t border-line">
          <div v-for="l in billing.lines" :key="l.label" class="py-3 border-b border-line grid gap-x-6 sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
            <dt class="text-sm/6 text-quiet">{{ l.label }}</dt>
            <dd class="text-sm/6 text-ink tabular-nums">{{ l.value }}<span v-if="l.under" class="block text-xs/5 text-quiet">{{ l.under }}</span></dd>
          </div>
        </dl>
      </section>

      <section v-if="billing.paid" aria-labelledby="billing-agents" class="space-y-3">
        <div>
          <h2 id="billing-agents" class="text-sm/6 font-bold text-ink">Extra agents</h2>
          <p class="text-xs/5 text-quiet text-pretty">Each is {{ money(billing.agentPrice) }} {{ billing.period === 'year' ? 'a year' : 'a month' }}. More count at once, and you pay for the rest of this period. Fewer count from the next payment on.</p>
        </div>
        <div class="flex flex-wrap items-center gap-3">
          <NumberField id="billing-extra" v-model="extra" aria-label="Extra agents" unit="agents" />
          <button type="button" :class="PRIMARY_BUTTON" :disabled="extra === String(billing.extraAgents)">Save</button>
        </div>
      </section>

      <PlanOffers v-if="billing.offers?.length" :title="billing.plan ? 'Change to' : 'Choose a plan'" :offers="billing.offers" :label="label"
        :current="billing.paid ? { id: billing.plan.id, period: billing.period } : null" @take="(o) => billing.paid && (to = o)">
        <template v-if="billing.paid">You see what it costs before anything changes.</template>
        <template v-else>You pay on Stripe's page, which shows any tax before you confirm. You can cancel at any time.</template>
      </PlanOffers>
    </template>

    <ModalShell v-if="to" show wide :title="`Change to ${to.name}?`" @close="to = null">
      <div data-test="billing-change" class="space-y-3 text-sm/6 text-quiet text-pretty">
        <p v-for="line in to.change" :key="line">{{ line }}</p>
      </div>
      <template #footer>
        <button type="button" :class="CANCEL_BUTTON" @click="to = null">Cancel</button>
        <button type="button" :class="PRIMARY_BUTTON">{{ to.confirm }}</button>
      </template>
    </ModalShell>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import { CANCEL_BUTTON, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchBilling } from '../api'
import { money } from '../money'
import { takeLabel } from '../offer'
import PlanOffers from './PlanOffers.vue'

const billing = ref(null)
const extra = ref('')
// The plan that a change to is asked about.
const to = ref(null)

const label = (o) => (billing.value.paid ? (o.id === billing.value.plan.id ? 'Pay by the year' : `Change to ${o.name}`) : takeLabel(o, billing.value.trialUsed))

onMounted(async () => {
  billing.value = await fetchBilling()
  extra.value = String(billing.value.extraAgents ?? '')
})
</script>
