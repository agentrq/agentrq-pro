<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Import data, under Export my data in the account's Your Data: the file
     Export my data downloads, from this server or another, brought into the
     account. The server checks it at once and imports it in the background,
     then emails the account. -->
<template>
  <div class="space-y-2">
    <p :class="HELP" class="max-w-prose">
      Bring in a file that Export my data downloaded, from this server or another: its workspaces, tasks, memories, presets, Pano docs and settings are added to your account. Imports take up to 4 MB.
    </p>
    <input ref="input" type="file" accept=".gz,application/gzip" class="hidden" data-test="import-file" @change="picked">
    <button type="button" data-test="import-data" :disabled="checking" :class="SECONDARY_BUTTON" @click="input.click()">
      <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M4 16v2a2 2 0 002 2h12a2 2 0 002-2v-2M17 9l-5-5m0 0L7 9m5-5v12" /></svg>
      {{ checking ? 'Checking…' : 'Import data' }}
    </button>
    <p v-if="started" data-test="import-started" role="status" class="text-xs text-gray-600 dark:text-zinc-300 max-w-prose">
      Your import has started. We'll email you when it's done.
    </p>
    <div v-if="refusal" data-test="import-reasons" role="alert" class="text-xs text-red-600 dark:text-red-400 max-w-prose space-y-1">
      <p class="font-bold">{{ refusal.message }}</p>
      <ul class="list-disc pl-4 space-y-0.5">
        <li v-for="(reason, i) in refusal.reasons" :key="i">{{ reason }}</li>
      </ul>
    </div>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import { importAccountData, MAX_UPLOAD, TOO_LARGE } from '../api'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { withClock } from '../../../agentrq/frontend/src/composables/useTimeFormat'
import { HELP, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'

const { notifyError } = useToasts()

const input = ref(null)
const checking = ref(false)
const started = ref(false)
// A file the server refused: its message and every reason.
const refusal = ref(null)

const retryTime = (at) => at.toLocaleString('en-US', withClock({ weekday: 'short', hour: '2-digit', minute: '2-digit' }))

async function picked(event) {
  const file = event.target.files[0]
  // The same file picked again must fire change again.
  event.target.value = ''
  if (!file) return
  started.value = false
  refusal.value = null
  if (file.size > MAX_UPLOAD) {
    notifyError(TOO_LARGE)
    return
  }
  checking.value = true
  try {
    await importAccountData(file)
    started.value = true
  } catch (e) {
    if (e.reasons?.length) {
      refusal.value = { message: e.message, reasons: e.reasons }
    } else {
      notifyError(e.retryAt ? `${e.message}. Try again after ${retryTime(e.retryAt)}.` : e.message)
    }
  } finally {
    checking.value = false
  }
}
</script>
