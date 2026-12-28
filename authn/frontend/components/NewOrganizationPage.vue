<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Asks before making an organization of their own for somebody who has none
     and is in another's: the profile menu leads here. Outside the app's shell,
     so it opens on a closed account too. -->
<template>
  <main class="min-h-screen flex items-center justify-center p-4 bg-gray-50 dark:bg-zinc-950">
    <div :class="['w-full max-w-md p-8 space-y-5', FORM_CARD]" data-test="new-organization">
      <LoadingState v-if="view === 'loading'" class="py-10" :label="waiting ? SERVER_AWAY : undefined" />

      <template v-else-if="view === 'error'">
        <h1 :class="TITLE">This page could not be loaded</h1>
        <div class="flex flex-wrap gap-2">
          <button type="button" :class="SECONDARY_BUTTON" @click="load">Try again</button>
          <button type="button" :class="SECONDARY_BUTTON" @click="toApp">Go to AgentRQ</button>
        </div>
      </template>

      <template v-else>
        <div class="space-y-2">
          <h1 :class="TITLE">Create an organization</h1>
          <p :class="TEXT">You get an organization of your own, named Personal, and move to it. It starts empty, and you stay a member of the organizations you are in.</p>
          <p v-if="note" data-test="new-organization-note" :class="TEXT">{{ note }}</p>
        </div>

        <p v-if="problem" role="alert" :class="ERROR">{{ problem }}</p>

        <div class="grid gap-2 sm:flex">
          <button type="button" :disabled="busy" :class="PRIMARY_BUTTON" @click="create">Create organization</button>
          <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="toApp">Cancel</button>
        </div>
      </template>
    </div>
  </main>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { fetchUser, forgetUser } from '../../../agentrq/frontend/src/api'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { ERROR, FORM_CARD, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToAccount } from '../account'
import { createOrganization, fetchAccounts } from '../api'
import { useAddOnSentences } from '../said'
import { sentence } from '../words'

const TITLE = 'text-lg font-bold text-gray-900 dark:text-zinc-50 break-words'
const TEXT = 'text-sm text-gray-600 dark:text-zinc-300'

const base = () => (window.__AGENTRQ_BASE_PATH__ || '').replace(/\/$/, '')
const toApp = () => window.location.assign(`${base()}/`)
const toSignIn = () => window.location.assign(`${base()}/login`)

const view = ref('loading')
const user = ref(null)
const note = useAddOnSentences('newOrganizationNote', user)
const busy = ref(false)
const problem = ref('')
const { read, waiting } = useServerWait()

// Who is signed in now, asked anew.
function ask() {
  forgetUser()
  return fetchUser()
}

async function load() {
  view.value = 'loading'
  try {
    const who = await read(ask)
    if (!who) return toSignIn()
    // In no organization at all, the app has a page of its own for them; with
    // one of their own, there is nothing to create.
    if (who.noAccount || (await read(() => fetchAccounts())).some((a) => a.accountId === who.id)) return toApp()
    user.value = who
    view.value = 'confirm'
  } catch (err) {
    // Removed from the organization their session is on: their own account.
    if (err.status === 403) return goToAccount('')
    view.value = 'error'
  }
}

// The server keeps a person to one, however often this is asked.
async function create() {
  // A second press before the button is drawn disabled.
  if (busy.value) return
  busy.value = true
  problem.value = ''
  try {
    // Another tab may have signed somebody else in, and this would be theirs.
    const now = await ask().catch((err) => {
      // Removed from the organization their session is on, which the switch
      // below mends.
      if (err.status === 403) throw err
      throw new Error('The server did not answer. Try again.')
    })
    if (now?.id !== user.value.id) return window.location.reload()
    await createOrganization()
    // Theirs is where they work now; still busy until the page goes.
    return await goToAccount('')
  } catch (err) {
    if (err.status === 403) return goToAccount('')
    problem.value = sentence(err.message)
  }
  busy.value = false
}

onMounted(load)
</script>
