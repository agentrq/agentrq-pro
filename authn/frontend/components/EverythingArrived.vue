<!--
  Copyright 2027 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Where the move of everything ends: what was merged, and that the agents have
     to be started again. -->
<template>
  <div data-test="organization-arrived" role="status" class="p-4 border border-gray-200 dark:border-zinc-800 bg-gray-50 dark:bg-zinc-900 rounded-sm text-xs text-gray-700 dark:text-zinc-300 space-y-2">
    <p>
      Everything you had is in this organization now. Your agents are stopped: start them again from
      <router-link data-test="organization-arrived-machines" to="/machines" class="font-bold underline underline-offset-2 text-gray-900 dark:text-zinc-100">Machines</router-link> or from a workspace.
    </p>
    <p v-if="merged.length" data-test="organization-merged" class="break-words max-h-40 overflow-y-auto" :tabindex="merged.length > 10 ? 0 : undefined">
      Merged with the one of the same name that was here: <span class="font-semibold text-gray-900 dark:text-zinc-100">{{ merged.join(', ') }}</span>.
    </p>
  </div>
</template>

<script setup>
import { takeMerged } from '../merged'

// The account worked on, which everything came to.
const props = defineProps({ accountId: { type: String, required: true } })
const merged = takeMerged(props.accountId)
</script>
