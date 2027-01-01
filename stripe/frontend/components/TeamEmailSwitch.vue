<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Whether the person gets the emails that the admins write by hand: on until
     they turn it off here or with the link in one. Nothing on a server that has
     none. -->
<template>
  <section v-if="offered || failed" data-test="team-emails" class="min-w-0 space-y-2">
    <h2 :class="LABEL">Emails from our team</h2>
    <label v-if="offered" class="flex items-center justify-between gap-4 p-4 bg-gray-50 dark:bg-zinc-800/50 rounded-sm cursor-pointer">
      <span id="team-emails-name" class="text-xs font-bold text-gray-700 dark:text-zinc-200">News, tips and questions about AgentRQ</span>
      <ToggleSwitch :model-value="on" :disabled="saving" aria-labelledby="team-emails-name" data-test="team-emails-switch" @update:model-value="save" />
    </label>
    <p v-else role="alert" :class="ERROR">Could not read this setting.</p>
    <p :class="HELP">Emails that your account needs come either way: about signing in, invitations, payments, the end of a trial and the deletion of data.</p>
  </section>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import ToggleSwitch from '../../../agentrq/frontend/src/components/ToggleSwitch.vue'
import { useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { ERROR, HELP, LABEL } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchTeamEmails, saveTeamEmails } from '../teamEmails'

const { notifyError } = useToasts()
const { read } = useServerWait()
const offered = ref(false)
const on = ref(false)
const failed = ref(false)
const saving = ref(false)

const show = (answer) => {
  offered.value = answer.offered
  on.value = answer.on
}

onMounted(async () => {
  try {
    show(await read(fetchTeamEmails))
  } catch {
    failed.value = true
  }
})

// Moved only by the server's answer.
async function save(next) {
  saving.value = true
  try {
    show(await saveTeamEmails(next))
  } catch (e) {
    notifyError(e.message)
  } finally {
    saving.value = false
  }
}
</script>
