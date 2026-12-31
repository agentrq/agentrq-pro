<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Where a member is sent whose organization has no plan: they have no
     Billing, so no price and nobody's name is here. Their teams can be exported
     all the same: the organization's data may be deleted one day. -->
<template>
  <div class="flex flex-col h-full w-full min-w-0 items-center justify-center p-6" data-test="no-plan-page">
    <p class="max-w-md text-center text-sm/6 text-ink text-pretty">Your organization has no active plan. An admin can change that.</p>
    <TeamExports class="mt-8 w-full max-w-md" />
  </div>
</template>

<script setup>
import TeamExports from '../components/TeamExports.vue'
</script>
