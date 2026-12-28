<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- One open invitation, in a list: where to, from whom, as what, until when. -->
<template>
  <div class="min-w-0">
    <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate" :title="invitation.organizationName">{{ invitation.organizationName }}</p>
    <p :class="HELP">{{ from }} · until {{ dayOf(invitation.expiresAt) }}</p>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { HELP } from '../../../agentrq/frontend/src/utils/formStyles'
import { dayOf, named } from '../words'

const props = defineProps({ invitation: { type: Object, required: true } })

// One that goes by the name of who invites names them once.
const from = computed(() => {
  const { invitedByName, organizationName, role } = props.invitation
  const as = role === 'admin' ? 'as an admin' : 'as a member'
  return invitedByName && invitedByName !== organizationName ? `${invitedByName} · ${as}` : named(as)
})
</script>
