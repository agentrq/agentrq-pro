<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The page behind an invitation, and the one that asks about those open to a
     person's address. Public: it opens signed out too. Nobody joins without
     having said yes here. -->
<template>
  <main class="min-h-screen flex items-center justify-center p-4 bg-gray-50 dark:bg-zinc-950">
    <div :class="['w-full max-w-md p-8 space-y-5', FORM_CARD]" data-test="invitation-page">
      <LoadingState v-if="view === 'loading'" class="py-10" :label="waiting ? SERVER_AWAY : undefined" />

      <template v-else-if="view === 'error'">
        <h1 :class="TITLE">The invitation could not be loaded</h1>
        <div class="flex gap-2">
          <button type="button" :class="SECONDARY_BUTTON" @click="load">Try again</button>
          <button v-if="user" type="button" :class="SECONDARY_BUTTON" @click="goOn">Go to AgentRQ</button>
        </div>
      </template>

      <template v-else-if="view === 'gone'">
        <h1 :class="TITLE">This invitation is no longer valid</h1>
        <p :class="TEXT">It expired, was taken back or was already answered. Ask whoever invited you for a new one.</p>
        <button type="button" :class="SECONDARY_BUTTON" @click="goOn">Go to AgentRQ</button>
      </template>

      <template v-else-if="view === 'declined'">
        <h1 :class="TITLE">You did not join {{ unnamed(invitation) ? `${invitation.organizationName}’s organization` : invitation.organizationName }}</h1>
        <button type="button" :class="SECONDARY_BUTTON" @click="goOn">Continue</button>
      </template>

      <template v-else-if="view === 'list'">
        <h1 :class="TITLE">You are invited</h1>
        <p v-if="problem" data-test="invitation-problem" role="alert" :class="ERROR">{{ problem }}</p>
        <ul class="divide-y divide-gray-100 dark:divide-zinc-800">
          <li v-for="i in mine" :key="i.id" data-test="invitation-row" class="py-3 space-y-2">
            <div class="min-w-0">
              <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate" :title="i.organizationName">{{ i.organizationName }}</p>
              <p :class="HELP">{{ i.invitedByName && !unnamed(i) ? `${i.invitedByName} · ${roleOf(i)}` : capital(roleOf(i)) }} · until {{ dayOf(i.expiresAt) }}</p>
            </div>
            <div class="flex gap-2">
              <button type="button" :disabled="busy" :class="PRIMARY_BUTTON" :aria-label="`Join ${i.organizationName}`" @click="join(i)">Join</button>
              <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" :aria-label="`No, thanks, ${i.organizationName}`" @click="decline(i)">No, thanks</button>
            </div>
          </li>
        </ul>
        <button type="button" :disabled="busy" :class="QUIET_BUTTON" @click="later">{{ asked ? 'Later' : 'Not now' }}</button>
      </template>

      <template v-else>
        <h1 :class="TITLE">{{ invitation.invitedByName ? `${invitation.invitedByName} invites you` : 'You are invited' }} to join {{ unnamed(invitation) ? 'their organization' : invitation.organizationName }}</h1>

        <template v-if="view === 'signedOut'">
          <p :class="TEXT">You would join {{ roleOf(invitation) }}, by signing in as <span class="font-semibold break-words">{{ invitation.email }}</span>. {{ KEPT }} The invitation holds until {{ dayOf(invitation.expiresAt) }}.</p>
          <p v-if="!providers.length" :class="TEXT">Signing in with a provider is not available on this server. Ask whoever runs it.</p>
          <div v-else class="space-y-2">
            <h2 :class="LABEL">Join by signing in</h2>
            <button v-for="p in providers" :key="p.path" type="button" data-test="invitation-signin" :disabled="busy"
                    :class="['w-full', SECONDARY_BUTTON]" @click="signIn(p)">Continue with {{ p.name }}</button>
          </div>
        </template>

        <template v-else-if="view === 'mismatch'">
          <p :class="TEXT">This invitation is for <span class="font-semibold break-words">{{ invitation.email }}</span>, and you are signed in as <span class="font-semibold break-words">{{ user.email }}</span>.</p>
          <div class="flex flex-wrap gap-2">
            <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="askSignOut">Sign in with another account</button>
            <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="goOn">Go to AgentRQ</button>
          </div>
        </template>

        <template v-else>
          <p :class="TEXT">You would join {{ roleOf(invitation) }}. {{ KEPT }} The invitation holds until {{ dayOf(invitation.expiresAt) }}.</p>
          <div class="flex gap-2">
            <button type="button" :disabled="busy" :class="PRIMARY_BUTTON" @click="join(invitation)">Join</button>
            <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="decline(invitation)">No, thanks</button>
          </div>
        </template>

        <p v-if="problem" data-test="invitation-problem" role="alert" :class="ERROR">{{ problem }}</p>
      </template>
    </div>
    <DeleteModal ref="modal" :show="unsent > 0" title="Sign out?" :message="`${unsent} ${unsent === 1 ? 'message' : 'messages'} not sent yet will be deleted.`"
                 confirm-label="Sign out" @close="unsent = 0" @confirm="signOut" />
  </main>
</template>

<script setup>
import { nextTick, onMounted, onUnmounted, ref, useTemplateRef } from 'vue'
import { API_BASE_URL, fetchUser } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { countUnsent, forgetPerson } from '../../../agentrq/frontend/src/composables/useForgetPerson'
import { usePushNotifications } from '../../../agentrq/frontend/src/composables/usePushNotifications'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { ERROR, FORM_CARD, HELP, LABEL, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToAccount } from '../account'
import {
  acceptInvitation, agreeToInvitation, askLater, declineInvitation,
  fetchMyInvitations, fetchSignInConfig, openInvitation, previewInvitation,
} from '../api'
import { dayOf, named as capital, sentence } from '../words'

const TITLE = 'text-lg font-bold text-gray-900 dark:text-zinc-50 break-words'
const TEXT = 'text-sm text-gray-600 dark:text-zinc-300'
// What joining changes for them, which nothing else says beforehand.
const KEPT = 'You keep your own account, and switch between the two in the profile menu.'
const QUIET_BUTTON = 'text-[10px] font-bold uppercase tracking-widest text-gray-500 dark:text-zinc-400 hover:underline pointer-coarse:min-h-11 disabled:opacity-40'
// Kept over the trip to the provider, and never put in an address after this.
const KEY = 'agentrq:invitation'
// The token this tab took to the provider.
const WENT = 'agentrq:invitation-signin'
const base = () => (window.__AGENTRQ_BASE_PATH__ || '').replace(/\/$/, '')

// A browser may refuse storage; the token of the link still works here.
function stored(run) {
  try {
    return run(window.sessionStorage)
  } catch {
    return null
  }
}

const query = new URLSearchParams(window.location.search)
const asked = query.has('ask')
// Asked about everything open, not about the one of a link.
const listing = asked || query.has('list')
const fragment = window.location.hash.slice(1)
if (fragment) {
  stored((s) => s.setItem(KEY, fragment))
  window.history.replaceState(window.history.state, '', window.location.pathname + window.location.search)
}
const token = listing ? '' : fragment || stored((s) => s.getItem(KEY))
const forget = () => stored((s) => { s.removeItem(KEY); s.removeItem(WENT) })

const view = ref('loading')
const invitation = ref(null)
const mine = ref([])
const user = ref(null)
const providers = ref([])
const busy = ref(false)
const problem = ref('')
const { read, waiting } = useServerWait()

// One nobody named goes by its founder's name: said once where they invite.
const unnamed = (i) => i.organizationName === i.invitedByName
const roleOf = (i) => (i.role === 'admin' ? 'as an admin' : 'as a member')
// Ended every way it can, a link's invitation answers the same. Not a 404: a
// server from before them answers that too, and the link is still good.
const isGone = (err) => err.status === 410

// Where the sign-in was going, if that is a page of this server.
function goOn() {
  const to = query.get('redirect_url')
  const url = to && new URL(to, window.location.origin)
  window.location.assign(url && url.origin === window.location.origin ? url.href : `${base()}/`)
}

function providersOf(config) {
  return [
    ...(config.googleLoginEnabled ? [{ name: 'Google', path: 'google' }] : []),
    ...(config.githubLoginEnabled ? [{ name: 'GitHub', path: 'github' }] : []),
    ...(config.oauth2Providers ?? []).map((p) => ({ name: p.name, path: `oauth2/${encodeURIComponent(p.id)}` })),
  ]
}

async function load() {
  view.value = 'loading'
  try {
    user.value = await read(() => fetchUser())
    if (user.value && !token) {
      mine.value = await read(() => fetchMyInvitations())
      if (!mine.value.length) return goOn()
      view.value = 'list'
    } else if (user.value) {
      const found = await read(() => openInvitation(token))
      invitation.value = found.invitation
      view.value = found.emailMatches ? 'answer' : 'mismatch'
    } else if (token) {
      const [shown, config] = await Promise.all([read(() => previewInvitation(token)), read(() => fetchSignInConfig())])
      invitation.value = shown
      providers.value = providersOf(config)
      view.value = 'signedOut'
    } else {
      window.location.assign(`${base()}/login`)
    }
  } catch (err) {
    if (isGone(err)) return gone()
    view.value = 'error'
  }
}

function gone() {
  forget()
  view.value = 'gone'
}

// One answer at a time; a refusal is said where the buttons are.
async function answer(call, refused) {
  busy.value = true
  problem.value = ''
  try {
    await call()
  } catch (err) {
    await refused(err)
  }
  busy.value = false
}

// What a refused answer about one invitation leaves to show.
async function refusedOne(err) {
  if (view.value !== 'list') {
    // By its id, one answered meanwhile is not found.
    if (isGone(err) || err.status === 404) return gone()
    problem.value = sentence(err.message)
    return
  }
  problem.value = sentence(err.message)
  mine.value = await fetchMyInvitations().catch(() => mine.value)
  if (!mine.value.length) gone()
}

const join = (i) => answer(async () => {
  const { accountId } = await acceptInvitation(i.id)
  forget()
  await goToAccount(accountId)
}, refusedOne)

const decline = (i) => answer(async () => {
  await declineInvitation(i.id)
  forget()
  if (view.value !== 'list') {
    view.value = 'declined'
    return
  }
  mine.value = mine.value.filter((other) => other.id !== i.id)
  if (!mine.value.length) goOn()
}, refusedOne)

// They stay open; a sign-in asks about them no more.
async function later() {
  if (asked) await answer(askLater, () => {})
  goOn()
}

// Pressing a sign-in button here is the yes.
const signIn = (p) => answer(async () => {
  await agreeToInvitation(token)
  stored((s) => s.setItem(WENT, token))
  window.location.assign(`${API_BASE_URL}/auth/${p.path}/login?invitation=yes`)
}, (err) => {
  if (isGone(err)) return gone()
  problem.value = sentence(err.message)
})

const { unsubscribe } = usePushNotifications()

// Signing out deletes what is not sent yet, so it asks first when there is any.
const unsent = ref(0)
const modal = useTemplateRef('modal')
async function askSignOut() {
  unsent.value = countUnsent()
  if (!unsent.value) return signOut()
  await nextTick()
  modal.value.focus()
}

async function signOut() {
  unsent.value = 0
  busy.value = true
  problem.value = ''
  // Before the session goes: taking it off the server needs it.
  await unsubscribe()
  const res = await fetch(`${API_BASE_URL}/auth/logout`, { method: 'POST', headers: { 'X-Requested-With': 'fetch' } }).catch(() => null)
  if (res?.ok) {
    // As the app's own sign-out does: nothing of theirs stays in this browser.
    await forgetPerson({ signedOut: true, userId: user.value.cacheKey ?? user.value.id })
    return window.location.reload()
  }
  problem.value = 'You are still signed in. Try again.'
  busy.value = false
}

// Another link opened in this tab changes the fragment alone, which loads
// nothing by itself.
const another = () => window.location.reload()
onUnmounted(() => window.removeEventListener('hashchange', another))

onMounted(async () => {
  window.addEventListener('hashchange', another)
  // Switched to only for who went to the provider from a link in this tab:
  // anybody can write such an address.
  const joined = query.get('joined')
  if (!joined || fragment || !token || stored((s) => s.getItem(WENT)) !== token) return load()
  forget()
  await goToAccount(joined)
})
</script>
