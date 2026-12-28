<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Billing at an address of its own, where an account without a plan is sent.
     Its settings, which have the same as a tab, stay open to it too. -->
<template>
  <div class="flex flex-col h-full w-full min-w-0 overflow-y-auto custom-scrollbar" data-test="billing-page">
    <div class="w-full px-4 py-2 mb-6 shrink-0">
      <h1 class="text-lg md:text-2xl font-black text-gray-800 dark:text-zinc-200 leading-tight">Billing</h1>
      <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">Your plan and what it costs.</p>
    </div>
    <div class="flex-1 px-4 pb-20 min-w-0">
      <div class="max-w-4xl bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm p-4 sm:p-8">
        <BillingPanel @shown="closed = $event.closed" />
      </div>
      <p v-if="closed" data-test="billing-leave" class="max-w-4xl mt-4 px-1 text-xs/5 text-quiet text-pretty">
        Without a plan you can still <router-link to="/settings?tab=profile" class="font-semibold underline text-ink">export your account’s data</router-link>
        or <router-link to="/settings?tab=danger" class="font-semibold underline text-ink">delete your account</router-link>.
      </p>
    </div>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import BillingPanel from '../components/BillingPanel.vue'

const closed = ref(false)
</script>
