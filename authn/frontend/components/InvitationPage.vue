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
            <InvitationSummary :invitation="i" />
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
            <TermsLine :config="config" />
            <!-- Who has no account yet gets one. -->
            <component :is="note" v-for="(note, i) in NOTES" :key="i" />
          </div>
        </template>

        <template v-else-if="view === 'mismatch'">
          <p :class="TEXT">This invitation is for <span class="font-semibold break-words">{{ invitation.email }}</span>, and you are signed in as <span class="font-semibold break-words">{{ user.email }}</span>.</p>
          <div class="flex flex-wrap gap-2">
            <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="askSignOut">Sign in with another account</button>
            <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="without">Go to AgentRQ</button>
          </div>
        </template>

        <template v-else>
          <p :class="TEXT">You would join {{ roleOf(invitation) }}. The invitation holds until {{ dayOf(invitation.expiresAt) }}.</p>
          <div class="flex gap-2">
            <button type="button" :disabled="busy" :class="PRIMARY_BUTTON" @click="join(invitation)">Join</button>
            <button type="button" :disabled="busy" :class="SECONDARY_BUTTON" @click="decline(invitation)">No, thanks</button>
          </div>
          <!-- They cannot join now, and need not say no to go on. -->
          <button v-if="problem" type="button" :disabled="busy" :class="QUIET_BUTTON" @click="goOn">Not now</button>
        </template>

        <p v-if="problem" data-test="invitation-problem" role="alert" :class="ERROR">{{ problem }}</p>
      </template>
    </div>
    <DeleteModal ref="modal" :show="unsent > 0" title="Sign out?" :message="`${unsent} ${unsent === 1 ? 'message' : 'messages'} not sent yet will be deleted.`"
                 confirm-label="Sign out" @close="unsent = 0" @confirm="signOut" />
  </main>
</template>

<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import { signUpNotes } from '../../../agentrq/frontend/src/addons'
import { API_BASE_URL, fetchUser } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import TermsLine from '../../../agentrq/frontend/src/components/TermsLine.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { ERROR, FORM_CARD, LABEL, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToAccount } from '../account'
import {
  acceptInvitation, agreeToInvitation, askLater, declineInvitation,
  fetchMyInvitations, fetchSignInConfig, openInvitation, previewInvitation,
} from '../api'
import { useSignOut } from '../signOut'
import { dayOf, NOT_NOW, sentence } from '../words'
import InvitationSummary from './InvitationSummary.vue'

const TITLE = 'text-lg font-bold text-gray-900 dark:text-zinc-50 break-words'
const TEXT = 'text-sm text-gray-600 dark:text-zinc-300'
// What joining changes for who has an account, which nothing else says
// beforehand. Said only signed out, where the page cannot tell them from
// somebody new, who gets none of their own by joining.
const KEPT = 'If you already have an account, you keep it, and switch between the two in the profile menu.'
const QUIET_BUTTON = 'text-[10px] font-bold uppercase tracking-widest text-gray-500 dark:text-zinc-400 hover:underline pointer-coarse:min-h-11 disabled:opacity-40'
// Kept over the trip to the provider, and never put in an address after this.
const KEY = 'agentrq:invitation'
// The token this tab took to the provider.
const WENT = 'agentrq:invitation-signin'
const NOTES = signUpNotes()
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
// Said once: not again when the page is loaded anew, as there may be a seat then.
const wait = query.has('wait')
if (wait) window.history.replaceState(window.history.state, '', window.location.pathname)
const forget = () => stored((s) => { s.removeItem(KEY); s.removeItem(WENT) })

const view = ref('loading')
const invitation = ref(null)
const mine = ref([])
const user = ref(null)
const providers = ref([])
const config = ref(null)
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

const notYet = wait ? NOT_NOW : ''

async function load() {
  view.value = 'loading'
  try {
    user.value = await read(() => fetchUser())
    if (user.value && !token) {
      mine.value = await read(() => fetchMyInvitations())
      if (!mine.value.length) return goOn()
      problem.value = notYet
      view.value = 'list'
    } else if (user.value) {
      const found = await read(() => openInvitation(token))
      invitation.value = found.invitation
      view.value = found.emailMatches ? 'answer' : 'mismatch'
      // They said yes on the way here, by signing in; without a store the page
      // does not know to which, and lists them all.
      if (found.emailMatches) problem.value = notYet
    } else if (token) {
      const [shown, signIns] = await Promise.all([read(() => previewInvitation(token)), read(() => fetchSignInConfig())])
      invitation.value = shown
      config.value = signIns
      providers.value = providersOf(signIns)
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

const { unsent, askSignOut, signOut } = useSignOut({ user, busy, problem })

// Going on without one for another address: the server is told, which gives
// somebody new an organization of their own. Not while an invitation of their
// own waits: telling it would put that one off too.
async function without() {
  const theirs = await fetchMyInvitations().catch(() => null)
  if (theirs?.length === 0) await answer(askLater, () => {})
  goOn()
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
