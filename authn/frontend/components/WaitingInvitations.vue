<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The invitations waiting for the person's answer, for a page that somebody
     with nowhere else to go is kept on. Nothing where there is none, or where
     they cannot be read. -->
<template>
  <div v-if="invitations.length" data-test="waiting-invitations" class="p-3 rounded-sm bg-gray-50 dark:bg-zinc-800/50 border border-line flex flex-col sm:flex-row sm:items-center gap-3">
    <div class="flex-1 min-w-0 space-y-2">
      <p class="text-xs/5 text-ink">You are invited to join {{ invitations.length === 1 ? 'an organization' : 'organizations' }}.</p>
      <InvitationSummary v-for="i in invitations" :key="i.id" :invitation="i" />
    </div>
    <router-link to="/organization-invitation?list=1" data-test="waiting-invitations-answer" :class="SECONDARY_BUTTON" class="shrink-0 text-center">Answer</router-link>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchMyInvitations } from '../api'
import InvitationSummary from './InvitationSummary.vue'

const invitations = ref([])
// Tried again while the server is away, as the page it is on is.
const { read } = useServerWait()
onMounted(async () => {
  invitations.value = await read(() => fetchMyInvitations()).catch(() => [])
})
</script>
