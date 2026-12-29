<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- For somebody in no organization, whom the app has nothing to show: their
     invitations, making an organization of their own, their data, signing out.
     Nothing is made until they ask. Outside the app's shell, which loads. -->
<template>
  <main class="min-h-screen flex items-center justify-center p-4 bg-gray-50 dark:bg-zinc-950">
    <div :class="['w-full max-w-md p-8 space-y-5', FORM_CARD]" data-test="no-organization">
      <LoadingState v-if="view === 'loading'" class="py-10" :label="waiting ? SERVER_AWAY : undefined" />

      <template v-else-if="view === 'error'">
        <h1 :class="TITLE">This page could not be loaded</h1>
        <button type="button" :class="SECONDARY_BUTTON" @click="load">Try again</button>
      </template>

      <template v-else-if="view === 'deleted'">
        <h1 :class="TITLE">Your account is deleted</h1>
        <button type="button" :class="SECONDARY_BUTTON" @click="toSignIn">Done</button>
      </template>

      <template v-else>
        <div class="space-y-1">
          <h1 :class="TITLE">You are not in an organization</h1>
          <p :class="TEXT">Signed in as <span class="font-semibold break-words">{{ user.name ? `${user.name} · ${user.email}` : user.email }}</span></p>
          <button type="button" :disabled="busy" :class="QUIET_BUTTON" @click="askSignOut">Sign out</button>
        </div>

        <p v-if="problem" data-test="no-organization-problem" role="alert" :class="ERROR">{{ problem }}</p>

        <div v-if="unread" class="space-y-2">
          <p data-test="no-organization-unread" role="alert" :class="ERROR">Your invitations could not be loaded.</p>
          <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="readInvitations">Try again</button>
        </div>

        <section v-if="invitations.length" aria-label="Your invitations">
          <ul class="divide-y divide-gray-100 dark:divide-zinc-800 border-y border-gray-100 dark:border-zinc-800">
            <li v-for="i in invitations" :key="i.id" data-test="invitation-row" class="py-3 space-y-2">
              <InvitationSummary :invitation="i" />
              <div class="flex gap-2">
                <button type="button" :disabled="busy" :class="PRIMARY_BUTTON" :aria-label="`Join ${i.organizationName}`" @click="join(i)">Join</button>
                <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" :aria-label="`No, thanks, ${i.organizationName}`" @click="decline(i)">No, thanks</button>
              </div>
            </li>
          </ul>
        </section>

        <div class="space-y-2">
          <p :class="TEXT">You can make an organization of your own, and invite others to it.</p>
          <p v-if="note" data-test="new-organization-note" :class="TEXT">{{ note }}</p>
          <button type="button" :disabled="busy" :class="invitations.length || unread ? SECONDARY_BUTTON : PRIMARY_BUTTON" @click="create">Create an organization</button>
          <p :class="HELP">If you were removed from one, what is yours there is kept, closed, and yours again if you are invited and join once more.</p>
        </div>

        <div class="pt-5 border-t border-gray-100 dark:border-zinc-800 grid gap-2 sm:flex">
          <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="exportData">Export my data</button>
          <button type="button" :disabled="busy" :class="[SECONDARY_BUTTON, DANGER_TEXT]" @click="askDelete">Delete my account</button>
        </div>
      </template>
    </div>
    <DeleteModal ref="modal" :show="unsent > 0" title="Sign out?" :message="`${unsent} ${unsent === 1 ? 'message' : 'messages'} not sent yet will be deleted.`"
                 confirm-label="Sign out" @close="unsent = 0" @confirm="signOut" />
    <DeleteModal :show="deleting" title="Delete your account?" :confirm-text="DELETE_PHRASE" confirm-label="Delete my account"
                 @close="deleting = false" @confirm="remove">
      <p>Everything your account holds is deleted for good, with your name, email address and picture, and you are signed out everywhere. What is yours in an organization is not deleted: it is kept there, closed, and nobody sees it.</p>
      <p v-if="kept" data-test="delete-account-kept">{{ kept }}</p>
    </DeleteModal>
  </main>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { API_BASE_URL, apiFetch, deleteAccount, exportAccountData, fetchUser, forgetUser } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { withClock } from '../../../agentrq/frontend/src/composables/useTimeFormat'
import { ERROR, FORM_CARD, HELP, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToAccount } from '../account'
import { acceptInvitation, createOrganization, declineInvitation, fetchMyInvitations } from '../api'
import { useAddOnSentences } from '../said'
import { endSession, useSignOut } from '../signOut'
import { sentence } from '../words'
import InvitationSummary from './InvitationSummary.vue'

const TITLE = 'text-lg font-bold text-gray-900 dark:text-zinc-50 break-words'
const TEXT = 'text-sm text-gray-600 dark:text-zinc-300'
const QUIET_BUTTON = 'text-[10px] font-bold uppercase tracking-widest text-gray-500 dark:text-zinc-400 hover:underline pointer-coarse:min-h-11 disabled:opacity-40'
const DANGER_TEXT = '!text-red-600 dark:!text-red-400'
// What the server asks to be typed: entity.AccountDeletionPhrase.
const DELETE_PHRASE = 'DELETE ALL MY DATA'
// How long the saved file's address outlives the click, for the browser to
// start reading it.
const REVOKE_DELAY_MS = 40_000

const base = () => (window.__AGENTRQ_BASE_PATH__ || '').replace(/\/$/, '')
const toApp = () => window.location.assign(`${base()}/`)
const toSignIn = () => window.location.assign(`${base()}/login`)

const view = ref('loading')
const user = ref(null)
const kept = useAddOnSentences('keptAtDeletion', user)
const note = useAddOnSentences('newOrganizationNote', user)
const invitations = ref([])
// Whether there may be invitations that could not be read.
const unread = ref(false)
const busy = ref(false)
const problem = ref('')
const { read, waiting } = useServerWait()
const { unsent, askSignOut, signOut } = useSignOut({ user, busy, problem })

// Who is signed in now, asked anew.
function ask() {
  forgetUser()
  return fetchUser()
}

// Renews the session; one that cannot be is left as it is.
const renew = () => apiFetch(`${API_BASE_URL}/auth/refresh`, { method: 'POST', headers: { 'X-Requested-With': 'fetch' } }).catch(() => {})

// Whether this page is still theirs: else they are sent where they belong.
function stays(who) {
  if (!who) return toSignIn(), false
  if (!who.noAccount) return toApp(), false
  return true
}

async function readInvitations() {
  unread.value = false
  try {
    invitations.value = await read(() => fetchMyInvitations())
  } catch {
    unread.value = true
  }
}

async function load() {
  view.value = 'loading'
  try {
    let who = await read(ask)
    // Joined, and never switched there: the session is still on themselves,
    // which a renewal moves.
    if (who?.noAccount) {
      await renew()
      who = await read(ask)
    }
    if (!stays(who)) return
    user.value = who
  } catch (err) {
    // Removed from the organization their session is on: their own account.
    if (err.status === 403) return goToAccount('')
    view.value = 'error'
    return
  }
  await readInvitations()
  view.value = 'choose'
}

// One thing at a time, and a refusal is said above.
async function act(call) {
  busy.value = true
  problem.value = ''
  try {
    // Another tab may have signed somebody else in, and this would be theirs.
    const now = await ask().catch(() => {
      throw new Error('The server did not answer. Try again.')
    })
    if (now?.id !== user.value.id) return window.location.reload()
    // Or joined them to an organization.
    if (!stays(now)) return
    await call()
  } catch (err) {
    problem.value = sentence(err.message)
  }
  busy.value = false
}

// After an answer to an invitation; a server that does not say changes nothing.
const after = async () => stays(await ask().catch(() => user.value))

const join = (i) => act(async () => {
  try {
    const { accountId } = await acceptInvitation(i.id)
    await goToAccount(accountId)
  } catch (err) {
    // What was refused may be gone by now, and that can have given them an
    // organization of their own.
    if (!await after()) return
    invitations.value = await fetchMyInvitations().catch(() => invitations.value)
    throw err
  }
})

// A first no gives somebody new an organization of their own.
const decline = (i) => act(async () => {
  await declineInvitation(i.id)
  invitations.value = invitations.value.filter((other) => other.id !== i.id)
  await after()
})

const create = () => act(async () => {
  await createOrganization()
  toApp()
})

const retryTime = (at) => at.toLocaleString('en-US', withClock({ weekday: 'short', hour: '2-digit', minute: '2-digit' }))

const exportData = () => act(async () => {
  let file
  try {
    file = await exportAccountData()
  } catch (err) {
    if (!err.retryAt) throw err
    throw new Error(`${sentence(err.message)} Try again after ${retryTime(err.retryAt)}`)
  }
  const url = URL.createObjectURL(file.blob)
  const a = document.createElement('a')
  a.href = url
  a.download = file.filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), REVOKE_DELAY_MS)
})

const deleting = ref(false)
function askDelete() {
  deleting.value = true
}
const remove = () => {
  deleting.value = false
  return act(async () => {
    await deleteAccount(DELETE_PHRASE)
    await endSession(user.value, { accountGone: true })
    view.value = 'deleted'
  })
}

onMounted(load)
</script>
