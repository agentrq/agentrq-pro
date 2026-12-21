<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Import data, under Export my data in the account's Your Data: the file
     Export my data downloads, from this server or another, brought into the
     account. The server checks it at once and says what it would bring in,
     leave as it is and leave out; only once the person approves that is it
     imported, in the background, and the account emailed. -->
<template>
  <div class="space-y-2">
    <p :class="HELP" class="max-w-prose" data-test="import-rules">
      Bring in a file that Export my data downloaded, from this server or another. Each task comes in once, keeping its id. Your first import brings in everything in the file; after that, a file brings in only what was made after the file you imported last was exported, and what is older, or already in your account, stays as it is. Imports take up to 4 MB.
    </p>
    <input ref="input" type="file" accept=".gz,application/gzip" class="hidden" data-test="import-file" @change="picked">
    <button v-if="!plan" type="button" data-test="import-data" :disabled="busy" :class="SECONDARY_BUTTON" @click="input.click()">
      <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M4 16v2a2 2 0 002 2h12a2 2 0 002-2v-2M17 9l-5-5m0 0L7 9m5-5v12" /></svg>
      {{ busy ? 'Checking…' : 'Import data' }}
    </button>
    <div v-if="plan" data-test="import-plan" role="region" aria-label="What this import does" class="text-xs text-gray-600 dark:text-zinc-300 max-w-prose space-y-1.5">
      <p class="font-bold">This file brings in:</p>
      <ul class="list-disc pl-4 space-y-0.5" data-test="import-counts">
        <li v-for="line in countLines" :key="line">{{ line }}</li>
      </ul>
      <p v-if="plan.counts.unchanged" data-test="import-unchanged">
        {{ plural(plan.counts.unchanged, 'record') }} stay as they are: older than the file you imported last, or already in your account.
      </p>
      <div v-if="plan.counts.skipped?.length" data-test="import-skipped">
        <p class="font-bold">Left out:</p>
        <ul class="list-disc pl-4 space-y-0.5">
          <li v-for="(why, i) in plan.counts.skipped" :key="i">{{ why }}</li>
        </ul>
      </div>
      <p class="font-bold" data-test="import-once">
        Each task comes in once: what this import leaves out cannot be imported later.
      </p>
      <div class="flex gap-2">
        <button type="button" data-test="import-confirm" :disabled="busy" :class="PRIMARY_BUTTON" @click="confirm">
          {{ busy ? 'Starting…' : 'Import' }}
        </button>
        <button type="button" data-test="import-cancel" :disabled="busy" :class="SECONDARY_BUTTON" @click="plan = null">
          Cancel
        </button>
      </div>
    </div>
    <p v-if="started" data-test="import-started" role="status" class="text-xs text-gray-600 dark:text-zinc-300 max-w-prose">
      Your import has started. We'll email you when it's done.
    </p>
    <div v-if="refusal" data-test="import-reasons" role="alert" class="text-xs text-red-600 dark:text-red-400 max-w-prose space-y-1">
      <p class="font-bold">{{ refusal.message }}</p>
      <!-- One reason is the message's already. -->
      <ul v-if="refusal.reasons.length > 1" class="list-disc pl-4 space-y-0.5">
        <li v-for="(reason, i) in refusal.reasons" :key="i">{{ reason }}</li>
      </ul>
    </div>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { importAccountData, MAX_UPLOAD, TOO_LARGE } from '../api'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { withClock } from '../../../agentrq/frontend/src/composables/useTimeFormat'
import { HELP, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'

const { notifyError } = useToasts()

const input = ref(null)
const busy = ref(false)
const started = ref(false)
// A file the server checked, waiting for the person's approval: the file,
// to send again, and what the server said it would do.
const plan = ref(null)
// A file the server refused: its message and every reason.
const refusal = ref(null)

const KINDS = [
  ['workspaces', 'workspace'], ['tasks', 'task'], ['messages', 'message'], ['memories', 'memory', 'memories'],
  ['presets', 'preset'], ['panoDocs', 'Pano doc'], ['settings', 'setting'],
]

const plural = (n, one, many = `${one}s`) => `${n} ${n === 1 ? one : many}`

const countLines = computed(() => KINDS.map(([key, one, many]) => plural(plan.value.counts[key] ?? 0, one, many)))

const retryTime = (at) => at.toLocaleString('en-US', withClock({ weekday: 'short', hour: '2-digit', minute: '2-digit' }))

// send sends the file, checked only or approved, and shows how it went.
async function send(file, confirm) {
  busy.value = true
  try {
    return await importAccountData(file, { confirm })
  } catch (e) {
    plan.value = null
    if (e.reasons?.length) {
      refusal.value = { message: e.message, reasons: e.reasons }
    } else {
      notifyError(e.retryAt ? `${e.message}. Try again after ${retryTime(e.retryAt)}.` : e.message)
    }
    return null
  } finally {
    busy.value = false
  }
}

async function picked(event) {
  const file = event.target.files[0]
  // The same file picked again must fire change again.
  event.target.value = ''
  if (!file) return
  started.value = false
  refusal.value = null
  plan.value = null
  if (file.size > MAX_UPLOAD) {
    notifyError(TOO_LARGE)
    return
  }
  const checked = await send(file, false)
  if (checked) plan.value = { file, counts: checked.counts }
}

async function confirm() {
  const { file } = plan.value
  if (await send(file, true)) {
    plan.value = null
    started.value = true
  }
}
</script>
