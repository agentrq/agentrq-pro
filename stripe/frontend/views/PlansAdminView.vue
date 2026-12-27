<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The admins' Plans page: the plans organizations can have, and one of them
     with its prices, agents and limits. AgentRQ keeps the plans, and makes
     them in Stripe when they are saved. -->
<template>
  <AdminLayout fill>
    <div class="flex flex-col w-full flex-1 min-h-0">
      <div class="w-full px-4 py-2 mb-6 shrink-0 flex flex-row items-start justify-between gap-4">
        <div class="flex flex-col min-w-0 flex-1">
          <h1 class="text-lg md:text-2xl font-black text-gray-800 dark:text-zinc-200 truncate leading-tight">
            <button v-if="plan" type="button" class="text-quiet hover:text-ink" @click="open(null)">Plans<span aria-hidden="true" class="mx-1.5">/</span></button>{{ plan ? plan.name : 'Plans' }}
          </h1>
          <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">{{ plan ? `${STATES[plan.state]}. ${onIt(plan)}` : 'What organizations can subscribe to, and how much each plan gives them.' }}</p>
        </div>
        <PageActionButton v-if="!plan" data-test="plan-new">New plan</PageActionButton>
        <button v-else type="button" data-test="plan-copy" :class="COMPACT_SECONDARY_BUTTON" class="shrink-0">Copy plan</button>
      </div>

      <div class="px-4 flex flex-col gap-4 flex-1 min-h-0">
        <LoadingState v-if="!plans" class="py-8" />

        <template v-else-if="!plan">
          <section v-if="undecided" data-test="plans-undecided" class="bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm p-4 sm:px-8 flex flex-col sm:flex-row sm:items-center gap-4">
            <div class="flex-1 min-w-0">
              <h2 class="text-sm/6 font-bold text-ink">{{ plural(undecided, 'organization') }} without a decision</h2>
              <p class="text-xs/5 text-quiet text-pretty">They were here before plans were turned on. Everything works for them until you decide.</p>
            </div>
            <div class="flex flex-wrap gap-2 shrink-0">
              <button type="button" :class="SECONDARY_BUTTON">No plan</button>
              <button type="button" :class="PRIMARY_BUTTON">Give them Free</button>
            </div>
          </section>

          <section class="bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm px-4 sm:px-8 py-3">
            <ul>
              <li v-for="p in plans" :key="p.id">
                <button type="button" data-test="plan-row" class="w-full py-3 text-left grid items-center gap-x-6 gap-y-0.5 grid-cols-[minmax(0,1fr)_auto] md:grid-cols-[minmax(0,1fr)_7rem_12rem_9rem] outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25 rounded-sm" @click="open(p)">
                  <span class="min-w-0">
                    <span class="block text-sm/6 font-semibold text-ink truncate">{{ p.name }}</span>
                    <span class="block text-xs/5 text-quiet truncate">{{ p.description }}</span>
                  </span>
                  <span class="text-xs/5 text-quiet text-right md:text-left">{{ STATES[p.state] }}</span>
                  <span class="text-xs/5 text-ink tabular-nums">{{ prices(p) }}</span>
                  <span class="text-xs/5 text-quiet tabular-nums text-right">{{ p.organizations ? plural(p.organizations, 'organization') : 'Nobody yet' }}</span>
                </button>
              </li>
            </ul>
          </section>
        </template>

        <SettingsPanel v-else title="Plan" help="AgentRQ keeps the plan, and makes its product and prices in Stripe when you save." @submit="asking = true">
          <SettingsCategory title="Name and sale">
            <SettingRow label="Name"><template #default="f"><input :id="f.id" v-model="plan.name" type="text" :class="FIELD" class="max-w-sm" /></template></SettingRow>
            <SettingRow label="Description" help="Shown under the name on the Billing page."><template #default="f"><input :id="f.id" v-model="plan.description" type="text" :class="FIELD" class="max-w-xl" /></template></SettingRow>
            <SettingRow label="Sale" help="Taken off sale, nobody new gets it, and who has it keeps it."><template #default><SegmentedControl v-model="plan.state" :options="SALE" aria-label="Sale" /></template></SettingRow>
            <SettingRow label="Trial" help="Once for each organization, before the first payment."><template #default="f"><NumberField :id="f.id" v-model="plan.trialDays" unit="days" placeholder="None" /></template></SettingRow>
          </SettingsCategory>
          <SettingsCategory title="Price for each person" :help="`A new price is for new customers. ${plan.organizations ? `${plural(plan.organizations, 'organization')} keep${plan.organizations === 1 ? 's' : ''} the price ${plan.organizations === 1 ? 'it has' : 'they have'}.` : ''}`">
            <SettingRow label="By the month"><template #default="f"><NumberField :id="f.id" v-model="plan.seatMonth" unit="US dollars a month" placeholder="Not sold" /></template></SettingRow>
            <SettingRow label="By the year"><template #default="f"><NumberField :id="f.id" v-model="plan.seatYear" unit="US dollars a year" placeholder="Not sold" /></template></SettingRow>
          </SettingsCategory>
          <SettingsCategory title="Active agents">
            <SettingRow label="Included" help="For each person paid for."><template #default="f"><NumberField :id="f.id" v-model="plan.agentsIncluded" unit="agents" /></template></SettingRow>
            <SettingRow label="Extra agent, by the month"><template #default="f"><NumberField :id="f.id" v-model="plan.agentMonth" unit="US dollars a month" placeholder="Not sold" /></template></SettingRow>
            <SettingRow label="Extra agent, by the year"><template #default="f"><NumberField :id="f.id" v-model="plan.agentYear" unit="US dollars a year" placeholder="Not sold" /></template></SettingRow>
            <SettingRow label="Most" help="For each person, with the extra ones."><template #default="f"><NumberField :id="f.id" v-model="plan.agentsMost" unit="agents" /></template></SettingRow>
          </SettingsCategory>
          <SettingsCategory title="Limits" help="They count for every organization on this plan as soon as you save. An empty field is the system default from the Limits page.">
            <SettingRow v-for="l in plan.limits" :key="l.key" :label="l.label"><template #default="f"><NumberField :id="f.id" v-model="l.value" :unit="l.unit" placeholder="Default" /></template></SettingRow>
          </SettingsCategory>
          <template #actions>
            <button type="button" :class="CANCEL_BUTTON" @click="open(null)">Cancel</button>
            <button type="submit" data-test="plan-save" :class="PRIMARY_BUTTON">Save</button>
          </template>
        </SettingsPanel>

        <ModalShell :show="asking" wide title="Lower the limit of machines to 5?" @close="asking = false">
          <div data-test="plan-lower" class="space-y-3 text-sm/6 text-quiet text-pretty">
            <p>{{ plural(plan.organizations, 'organization') }} are on {{ plan.name }}, and 3 of them have more than 5 machines. Nothing is stopped or removed, but they cannot add a machine until they have fewer than 5.</p>
            <p>To let them keep what they have, copy the plan, change the copy, and take this one off sale.</p>
          </div>
          <template #footer>
            <button type="button" :class="CANCEL_BUTTON" @click="asking = false">Cancel</button>
            <button type="button" :class="SECONDARY_BUTTON">Copy plan instead</button>
            <button type="button" :class="PRIMARY_BUTTON">Lower it for all</button>
          </template>
        </ModalShell>
      </div>
    </div>
  </AdminLayout>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import AdminLayout from '../../../agentrq/frontend/src/components/AdminLayout.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import PageActionButton from '../../../agentrq/frontend/src/components/PageActionButton.vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import SettingRow from '../../../agentrq/frontend/src/components/SettingRow.vue'
import SettingsCategory from '../../../agentrq/frontend/src/components/SettingsCategory.vue'
import SettingsPanel from '../../../agentrq/frontend/src/components/SettingsPanel.vue'
import { CANCEL_BUTTON, COMPACT_SECONDARY_BUTTON, FIELD, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchPlans } from '../api'
import { money, plural } from '../money'

const STATES = { given: 'Given by an admin', draft: 'Draft', onSale: 'On sale', offSale: 'Not on sale' }
const SALE = [{ value: 'draft', label: 'Draft' }, { value: 'onSale', label: 'On sale' }, { value: 'offSale', label: 'Not on sale' }]

const plans = ref(null)
const undecided = ref(0)
const plan = ref(null)
const asking = ref(false)

const prices = (p) => (p.seatMonth ? `${money(p.seatMonth)} a month, ${money(p.seatYear)} a year` : 'No price')
const onIt = (p) => (p.organizations ? `${plural(p.organizations, 'organization')} on it.` : 'Nobody is on it.')
const dollars = (cents) => (cents ? String(cents / 100) : '')

function open(p) {
  asking.value = false
  plan.value = p && {
    ...p, trialDays: String(p.trialDays || ''), agentsIncluded: String(p.agentsIncluded), agentsMost: String(p.agentsMost),
    seatMonth: dollars(p.seatMonth), seatYear: dollars(p.seatYear), agentMonth: dollars(p.agentMonth), agentYear: dollars(p.agentYear), limits: p.limits.map((l) => ({ ...l })),
  }
}

onMounted(async () => {
  const answer = await fetchPlans()
  plans.value = answer.plans
  undecided.value = answer.undecided
})
</script>
