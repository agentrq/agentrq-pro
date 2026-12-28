<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Nothing to see. A sign-in starts on the person's own account: one who
     deleted its organization is moved on to another they work in. In the
     shell's switchers, the one part drawn for a closed account too. -->
<template></template>

<script setup>
import { onMounted } from 'vue'
import { useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { pageAccount } from '../../../agentrq/frontend/src/utils/pageAccount'
import { fetchOrganizations } from '../api'
import { switchAccount } from '../switch'

// The shell gives its switchers a class and `collapsed`.
defineOptions({ inheritAttrs: false })

const { read } = useServerWait()

onMounted(async () => {
  if (pageAccount()) return // on another account already
  try {
    const { accounts, ownDeleted } = await read(() => fetchOrganizations())
    // With no other left there is nowhere to go.
    if (ownDeleted && accounts.length) await switchAccount(accounts[0].accountId)
  } catch (e) {
    console.error('Failed to leave a deleted organization:', e)
  }
})
</script>
