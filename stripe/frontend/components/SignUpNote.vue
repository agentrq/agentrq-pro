<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- What signing up means for somebody's mailbox, under the terms. Nothing on a
     server that sends no such emails. -->
<template>
  <p v-if="offered" data-test="sign-up-emails" class="text-center text-balance text-[11px] text-gray-500 dark:text-zinc-400">We may email you about AgentRQ: news, tips and questions. You can unsubscribe at any time.</p>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { teamEmailsOffered } from '../teamEmails'

const offered = ref(false)
onMounted(async () => {
  // Without an answer nothing is said: the page is there to sign in.
  offered.value = await teamEmailsOffered().catch(() => false)
})
</script>
