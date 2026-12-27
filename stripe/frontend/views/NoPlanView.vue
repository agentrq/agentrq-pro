<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- In place of every page for an organization without a plan: the plans, and
     what still works. -->
<template>
  <div class="flex-1 min-h-0 overflow-y-auto bg-zinc-50 dark:bg-zinc-950 px-4 py-8 sm:py-14">
    <main data-test="no-plan" class="mx-auto w-full max-w-3xl space-y-4">
      <LoadingState v-if="!billing" class="py-20" />
      <template v-else>
        <div class="flex items-center justify-between gap-4 px-1">
          <p class="text-xs/5 text-quiet truncate">Signed in as {{ billing.email }}</p>
          <button type="button" :class="COMPACT_SECONDARY_BUTTON" class="shrink-0">Sign out</button>
        </div>
        <section :class="FORM_CARD" class="p-5 sm:p-8 space-y-8">
          <div>
            <h1 class="text-lg md:text-2xl font-black text-ink text-balance">{{ billing.title }}</h1>
            <p class="mt-1 text-sm/6 text-quiet text-pretty">{{ billing.says }}</p>
          </div>
          <PlanOffers title="Choose a plan" :offers="billing.offers" :label="(o) => takeLabel(o, billing.trialUsed)">
            You pay on Stripe's page, which shows any tax before you confirm. You can cancel at any time.
          </PlanOffers>
        </section>
        <section :class="FORM_CARD" class="p-5 sm:px-8 sm:py-6" aria-labelledby="no-plan-else">
          <h2 id="no-plan-else" class="text-sm/6 font-bold text-ink">Without a plan</h2>
          <ul class="mt-2">
            <li class="py-3 border-b border-line flex flex-wrap items-center justify-between gap-3">
              <p class="min-w-0 flex-1 basis-60 text-sm/6 text-quiet">Take a copy of your data with you.</p>
              <button type="button" :class="SECONDARY_BUTTON">Export my data</button>
            </li>
            <li class="pt-3 flex flex-wrap items-center justify-between gap-3">
              <p class="min-w-0 flex-1 basis-60 text-sm/6 text-quiet">Delete your account and everything in it.</p>
              <button type="button" :class="DANGER_BUTTON">Delete my account</button>
            </li>
          </ul>
        </section>
      </template>
    </main>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { COMPACT_SECONDARY_BUTTON, DANGER_BUTTON, FORM_CARD, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchBilling } from '../api'
import { takeLabel } from '../offer'
import PlanOffers from '../components/PlanOffers.vue'

const billing = ref(null)
onMounted(async () => { billing.value = await fetchBilling() })
</script>
