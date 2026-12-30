<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- For whoever invites, while the server takes no new accounts. It says it to
     all and before an address is typed: said of one address, it would tell
     whether that one has an account. -->
<template>
  <p v-if="off" data-test="invite-sign-ups-off" class="text-xs text-gray-700 dark:text-zinc-300">This server takes no new accounts. Only people who already have one can join.</p>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { fetchSignInConfig } from '../api'

const off = ref(false)
onMounted(async () => {
  // Unread, nothing is said: an invitation works or not all the same.
  off.value = !!(await fetchSignInConfig().catch(() => null))?.signUpsOff
})
</script>
