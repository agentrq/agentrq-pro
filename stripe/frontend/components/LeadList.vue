<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The organizations without a subscription, for an admin to follow up on:
     who they are, what was written down about them, and an email to one. -->
<template>
  <LoadingState v-if="loading && !answer" class="py-8" :label="waiting ? SERVER_AWAY : undefined" />
  <div v-else-if="!answer" data-test="leads-failed" role="alert">
    <p :class="ERROR">{{ error }}</p>
    <button type="button" data-test="leads-retry" :class="['mt-3', SECONDARY_BUTTON]" @click="load">Try again</button>
  </div>
  <!-- The page itself does not scroll. -->
  <div v-else data-test="leads" class="flex-1 min-h-0 overflow-y-auto -mx-1 px-1 pb-1 space-y-4">
    <p v-if="answer.lacks" data-test="leads-lacks" class="text-xs/5 text-ink text-pretty">{{ answer.lacks }}</p>
    <form data-test="leads-search" class="sm:max-w-xl" @submit.prevent="search()">
      <FormField v-slot="{ id, describedBy, invalid }" label="Find people" :error="wrong" description="Email addresses, names, and ids of accounts or organizations: several at once, each name on a line of its own or after a comma.">
        <!-- No input: it would paste a column of ids as one. -->
        <textarea :id="id" v-model="asked" data-test="leads-search-field" rows="2" :aria-describedby="describedBy" :aria-invalid="invalid" :class="fieldClass(invalid)" @keydown.enter.exact.prevent="search()" />
      </FormField>
      <div class="mt-2 flex flex-wrap gap-2">
        <button type="submit" data-test="leads-search-button" :disabled="searching || !asked.trim()" :class="SECONDARY_BUTTON">{{ searching ? 'Searching…' : 'Search' }}</button>
        <button v-if="found" type="button" data-test="leads-search-clear" :class="SECONDARY_BUTTON" @click="clear">Back to the list</button>
      </div>
    </form>
    <div v-if="found" role="status" class="space-y-2">
      <p data-test="leads-found" class="text-sm/6 text-ink">{{ rows.length ? `${found.more ? 'The first ' : ''}${rows.length.toLocaleString('en-US')} found.` : 'Nobody found.' }}{{ found.more ? ' Search for more of the name to see the others.' : '' }}</p>
      <p v-if="found.missing.length" data-test="leads-missing" class="text-xs/5 text-quiet break-words">Nobody has {{ found.missing.length === 1 ? 'the id' : 'the ids' }} {{ found.missing.join(', ') }}.</p>
      <div v-for="a in found.addresses" :key="a.email" data-test="leads-address" class="flex flex-wrap items-center gap-x-3 gap-y-2 text-xs/5 text-quiet">
        <span class="min-w-0 break-words">No account here has {{ a.email }}.<strong v-if="a.unsubscribed" class="font-semibold text-ink"> Unsubscribed</strong></span>
        <button v-if="!a.unsubscribed" type="button" data-test="leads-address-off" :disabled="busy" :aria-label="`Unsubscribe ${a.email}`" :class="BUTTON" @click="stopping = { email: a.email }">Unsubscribe</button>
      </div>
    </div>
    <div v-else class="sm:max-w-sm">
      <label for="leads-reason" :class="LABEL" class="mb-1.5">Why they are here</label>
      <select id="leads-reason" data-test="leads-reason" :class="FIELD" :value="reason" @change="go({ reason: $event.target.value })">
        <option value="">All reasons</option>
        <option v-for="r in answer.reasons" :key="r.reason" :value="r.reason">{{ REASONS[r.reason] }} ({{ r.count.toLocaleString('en-US') }})</option>
      </select>
    </div>
    <p v-if="error" role="alert" data-test="leads-error" :class="ERROR">{{ error }}</p>
    <p v-if="!found && !answer.count" data-test="leads-none" class="text-sm/6 text-quiet">Nobody to follow up on{{ reason ? ' for this reason' : '' }}.</p>
    <section v-else-if="rows.length" class="bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm px-4 sm:px-8 py-1">
      <ul class="divide-y divide-gray-100 dark:divide-zinc-800">
        <li v-for="l in rows" :key="l.id" data-test="lead-row" class="py-4 grid gap-x-6 gap-y-3 md:grid-cols-[minmax(0,1fr)_auto]">
          <div class="min-w-0">
            <h2 class="text-sm/6 font-semibold break-words" :class="l.done ? 'text-quiet' : 'text-ink'">{{ l.organization || l.name || l.email }}</h2>
            <p class="text-xs/5 text-quiet break-words">{{ [l.organization && l.name, l.email].filter(Boolean).join(' · ') }}</p>
            <p v-if="l.standing" data-test="lead-standing" class="text-xs/5 text-ink">Not on the list: {{ standingSays(l.standing, answer.freeName) }}</p>
            <p v-for="says in reasonsSay(l)" :key="says" data-test="lead-reason" class="text-xs/5 text-ink tabular-nums">{{ says }}</p>
            <p v-if="l.contactedAt" data-test="lead-contacted" class="text-xs/5 text-quiet tabular-nums break-words">Contacted {{ doneSays(l.contactedAt, l.contactedBy, admins) }}</p>
            <p v-if="l.done" data-test="lead-done" class="text-xs/5 text-quiet tabular-nums break-words">Done {{ doneSays(l.doneAt, l.doneBy, admins) }}</p>
            <p v-if="l.unsubscribed" data-test="lead-unsubscribed" class="text-xs/5 font-semibold text-ink">Unsubscribed</p>
            <p v-if="l.note && noting !== l.id" data-test="lead-note" class="mt-1 text-xs/5 text-ink whitespace-pre-wrap break-words">{{ l.note }}</p>
          </div>
          <div class="flex flex-wrap md:justify-end content-start gap-2">
            <button v-if="!l.standing" type="button" data-test="lead-done-button" :disabled="busy" :aria-label="`${l.done ? 'Not done' : 'Done'}: ${l.organization}`" :class="BUTTON" @click="save(l, { done: !l.done })">{{ l.done ? 'Not done' : 'Done' }}</button>
            <button v-if="l.organization" type="button" data-test="lead-note-button" :disabled="busy" :aria-expanded="noting === l.id" :aria-label="`Note about ${l.organization}`" :class="BUTTON" @click="note(l)">Note</button>
            <button v-if="!l.unsubscribed" type="button" data-test="lead-off" :disabled="busy || !l.email" :aria-label="`Unsubscribe ${l.name || l.email || l.organization}`" :class="BUTTON" @click="stopping = l">Unsubscribe</button>
            <button type="button" data-test="lead-write" :disabled="busy || !!answer.lacks || l.unsubscribed || !l.email" :aria-label="`Write to ${l.name || l.email || l.organization}`" :class="BUTTON" @click="writing = l">Write</button>
          </div>
          <form v-if="noting === l.id" data-test="lead-note-form" class="md:col-span-2 space-y-3" @submit.prevent="save(l, { note: typed })">
            <FormField v-slot="{ id, describedBy }" label="Note" description="Plain text. Only admins see it here.">
              <textarea :id="id" ref="area" v-model="typed" data-test="lead-note-field" rows="3" maxlength="4000" placeholder="The person can see this in their export" :aria-describedby="describedBy" :class="FIELD" />
            </FormField>
            <div :class="BUTTON_ROW">
              <button type="button" data-test="lead-contacted-button" :disabled="busy" :class="[SECONDARY_BUTTON, 'mr-auto']" @click="save(l, { contacted: true, ...(typed !== l.note && { note: typed }) })">Contacted elsewhere</button>
              <button type="button" :class="CANCEL_BUTTON" @click="noting = ''">Cancel</button>
              <button type="submit" data-test="lead-note-save" :disabled="busy || typed === l.note" :class="PRIMARY_BUTTON">Save note</button>
            </div>
          </form>
        </li>
      </ul>
    </section>
    <nav v-if="!found && pages > 1" aria-label="Pages" class="flex flex-wrap items-center gap-3">
      <button type="button" data-test="leads-newer" :disabled="busy || loading || answer.page === 1" :class="SECONDARY_BUTTON" @click="go({ page: answer.page - 1 })">Newer</button>
      <button type="button" data-test="leads-older" :disabled="busy || loading || answer.page === pages" :class="SECONDARY_BUTTON" @click="go({ page: answer.page + 1 })">Older</button>
      <span data-test="leads-page" class="text-xs/5 text-quiet tabular-nums">Page {{ answer.page }} of {{ pages }}</span>
    </nav>
    <p v-if="!found && answer.free" data-test="leads-free" class="text-xs/5 text-quiet text-pretty">{{ plural(answer.free, 'organization') }} on {{ answer.freeName }} {{ answer.free === 1 ? 'is' : 'are' }} not in this list until it ends for them.</p>
  </div>

  <LetterDialog v-if="writing" :lead="writing" :admins="admins" :drafts="drafts" @close="writing = null" @sent="sent" @stale="again" @signed-out="emit('signed-out')" />
  <DeleteModal :show="!!stopping" title="Unsubscribe them?" confirm-label="Unsubscribe" @close="stopping = null" @confirm="off"
               :message="`${stopping?.email} gets no more emails from your team: news, tips and questions. Emails that an account needs still come. Only they can turn it on again, in their own settings.`" />
</template>

<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { fetchAdmins } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import FormField from '../../../agentrq/frontend/src/components/FormField.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { BUTTON_ROW, CANCEL_BUTTON, COMPACT_SECONDARY_BUTTON, ERROR, FIELD, fieldClass, LABEL, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchLeads, saveLead, searchLeads, takeOff } from '../adminApi'
import { doneSays, REASONS, reasonsSay, standingSays } from '../followUp'
import { plural } from '../money'
import LetterDialog from './LetterDialog.vue'

const BUTTON = `${COMPACT_SECONDARY_BUTTON} pointer-coarse:min-h-11`

const emit = defineEmits(['signed-out'])
const route = useRoute()
const router = useRouter()
const { addToast, notifyError } = useToasts()
const { read, waiting } = useServerWait()
// The server's answer, null until it is read.
const answer = ref(null)
// The admins by their ids, null while they are not known: it then says when alone.
const admins = ref(null)
const loading = ref(false)
const error = ref('')
const busy = ref(false)
// The id of the one whose note is open, and what is typed there.
const noting = ref('')
const typed = ref('')
const area = ref(null)
// The one that is written to, and what was typed to each, by id: a dialog closed
// by mistake loses nothing.
const writing = ref(null)
const drafts = {}
// What is looked for, and who was found, null while the list is shown. It is in no
// address: that is kept by the browser, and has people's own in it.
const asked = ref('')
const found = ref(null)
// What those who are shown were found by.
let searched = ''
const searching = ref(false)
const wrong = ref('')
// Who is about to be unsubscribed: one of the rows, or { email }.
const stopping = ref(null)
const rows = computed(() => (found.value ?? answer.value).organizations)

const reason = computed(() => (Object.hasOwn(REASONS, route.query.reason ?? '') ? route.query.reason : ''))
const pages = computed(() => Math.ceil(answer.value.count / answer.value.pageSize))

const go = (to) => router.push({ query: { followUp: 1, ...(reason.value && { reason: reason.value }), ...to } })

// Counts the readings: one that a later one overtook says nothing.
let turn = 0
async function load() {
  const mine = ++turn
  loading.value = true
  error.value = ''
  try {
    const got = await read(() => fetchLeads(reason.value, Number(route.query.page) || 1))
    if (mine !== turn) return
    if (!got) return emit('signed-out')
    answer.value = got
  } catch (e) {
    if (mine === turn) error.value = e.message
  } finally {
    if (mine === turn) loading.value = false
  }
}

// Both, as a search is over the list.
function change(how) {
  for (const shown of [answer.value, found.value]) if (shown) shown.organizations = shown.organizations.map(how)
}
const replace = (lead) => change((l) => (l.id === lead.id ? lead : l))

// again reads what is shown anew, whatever is typed in the field by now.
async function search(again = false) {
  const text = again ? searched : asked.value.trim()
  if (!text || searching.value) return
  wrong.value = ''
  searching.value = true
  try {
    const got = await searchLeads(text)
    if (!got) return emit('signed-out')
    if (!again) noting.value = ''
    searched = text
    found.value = got
  } catch (e) {
    wrong.value = e.message
  } finally {
    searching.value = false
  }
}

function clear() {
  found.value = null
  asked.value = wrong.value = noting.value = ''
}

// As the server compares two addresses: letters beyond ASCII stay.
const fold = (email) => email.replace(/[A-Z]/g, (c) => c.toLowerCase())

// What is shown, read anew.
const again = () => Promise.all([load(), found.value && search(true)])

async function off() {
  const who = stopping.value
  stopping.value = null
  busy.value = true
  try {
    if (!await takeOff(who.id ? { id: who.id } : { email: who.email })) return emit('signed-out')
    // Every organization of theirs, however the address is written.
    const same = (a) => (fold(a.email) === fold(who.email) ? { ...a, unsubscribed: true } : a)
    change(same)
    if (found.value) found.value.addresses = found.value.addresses.map(same)
    addToast(`${who.email} is unsubscribed.`, 'success')
  } catch (e) {
    notifyError(e.message)
  } finally {
    busy.value = false
  }
}

async function note(l) {
  noting.value = noting.value === l.id ? '' : l.id
  typed.value = l.note
  await nextTick()
  // One of a list, in a v-for.
  area.value?.[0]?.focus()
}

async function save(l, what) {
  busy.value = true
  try {
    const lead = await saveLead(l.id, { ...what, revision: l.revision, ...(l.standing && { found: true }) })
    if (!lead) return emit('signed-out')
    replace(lead)
    if (!('done' in what)) noting.value = ''
  } catch (e) {
    notifyError(e.message)
    // What is typed stays, beside what is there now.
    if (e.status === 409 || e.status === 404) await again()
  } finally {
    busy.value = false
  }
}

function sent(lead) {
  delete drafts[lead.id]
  writing.value = null
  // Another organization of theirs says so too, and one more may be listed.
  replace(lead)
  addToast(`Email sent to ${lead.email}.`, 'success')
  if (lead.noCopy?.length) notifyError(`The copy to ${lead.noCopy.join(' and ')} may not have arrived. ${lead.email} has the email: do not send it again.`)
}

watch(() => [route.query.reason, route.query.page], () => {
  noting.value = ''
  load()
})
load()
fetchAdmins().then((list) => { admins.value = list }, () => {})
</script>
