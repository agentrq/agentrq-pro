<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The person's organization in the account's settings: its name, which its
     admins change, its plan and its people, and its deletion for who may. Laid
     out as the Profile tab, the deletion as the Danger Zone. -->
<template>
  <div ref="panel" data-test="settings-organization" tabindex="-1" class="outline-none space-y-8 animate-in fade-in slide-in-from-bottom-2 duration-300">
    <LoadingState v-if="loading" class="py-20" :label="waiting ? SERVER_AWAY : undefined" />

    <div v-else-if="!organization" data-test="organization-error" role="alert">
      <p :class="ERROR">Your organization could not be loaded.</p>
      <button type="button" data-test="organization-retry" :class="['mt-3', SECONDARY_BUTTON]" @click="retry">Try again</button>
    </div>

    <template v-else>
      <p v-if="arrived" data-test="organization-arrived" role="status" class="p-4 border border-gray-200 dark:border-zinc-800 bg-gray-50 dark:bg-zinc-900 rounded-sm text-xs text-gray-700 dark:text-zinc-300">
        Everything you had is in this organization now. Your agents are stopped: start them again from
        <router-link data-test="organization-arrived-machines" to="/machines" class="font-bold underline underline-offset-2 text-gray-900 dark:text-zinc-100">Machines</router-link> or from a workspace.
      </p>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-6">
        <div class="space-y-2 min-w-0">
          <label for="organization-name" :class="LABEL">Organization</label>
          <form v-if="renames" data-test="organization-rename" class="flex gap-2" @submit.prevent="rename">
            <input id="organization-name" v-model="name" data-test="organization-name" type="text" required maxlength="60" autocomplete="off" :readonly="saving" @input="refused = ''"
                   :aria-describedby="refused ? 'organization-name-error' : undefined" :class="['min-w-0 flex-1', fieldClass(!!refused)]" />
            <button v-if="changed" type="submit" data-test="organization-save" :disabled="saving" :class="PRIMARY_BUTTON">Save</button>
          </form>
          <input v-else id="organization-name" data-test="organization-name" :value="organization.name" :title="organization.name" type="text" readonly :class="READONLY_FIELD" />
          <p v-if="refused" id="organization-name-error" data-test="organization-name-error" role="alert" :class="ERROR">{{ refused }}</p>
        </div>
        <!-- With an add-on that has the plans, its own tab says it. -->
        <div v-if="organization.plan !== 'unknown'" class="space-y-2 min-w-0">
          <label for="organization-plan" :class="LABEL">Plan</label>
          <input id="organization-plan" data-test="organization-plan" :value="plan" type="text" readonly :class="READONLY_FIELD" />
        </div>
      </div>

      <PeopleSection :organization="organization" :invitations="invitations" :unread="unread" :me="user?.id"
                     :refresh="refresh" />

      <MoveEverythingSection v-if="elsewhere" :account-id="user.accountId || user.id" />

      <div v-if="organization.deletable" data-test="organization-deletion" class="p-6 border border-red-200 dark:border-red-900/50 bg-red-50 dark:bg-red-900/10 rounded-sm flex flex-col md:flex-row md:items-center justify-between gap-6 shadow-sm">
        <div class="flex-1 min-w-0">
          <h2 class="text-sm font-bold text-red-600 dark:text-red-500">Delete Organization</h2>
          <p class="text-[11px] text-gray-600 dark:text-zinc-400 mt-1 font-medium">
            Permanently delete this organization and all of its data. This action is irreversible. Your account, your sign-in and your other organizations stay. If you want a copy, export your data from
            <router-link data-test="organization-export" class="font-bold underline underline-offset-2 text-gray-900 dark:text-zinc-100" :to="{ query: { tab: 'profile' } }">Profile</router-link> first.
          </p>
        </div>
        <button type="button" data-test="delete-organization" :disabled="deleting" @click="confirming = true"
                :class="['whitespace-nowrap', DANGER_BUTTON]">{{ deleting ? 'Deleting…' : 'Delete organization' }}</button>
      </div>

      <component :is="deletionDialog" :show="confirming" title="Delete this organization?" :organization-id="organization.id" :confirm-text="organization.name" confirm-label="Delete organization"
                 @close="confirming = false" @confirm="remove">
        <p>Its workspaces, tasks, messages, files, memories, skills, Pano docs, machines and connections are deleted for good, agents on its machines that are online stop, and open invitations are taken back.</p>
        <p v-if="kept" data-test="delete-organization-kept">{{ kept }}</p>
        <p>You then work in your other organization.</p>
      </component>
    </template>
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, ref, useTemplateRef, watch } from 'vue'
import { fetchUser } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { closedAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import { DANGER_BUTTON, ERROR, LABEL, PRIMARY_BUTTON, READONLY_FIELD, SECONDARY_BUTTON, fieldClass } from '../../../agentrq/frontend/src/utils/formStyles'
import { deleteOrganization, fetchAccounts, fetchInvitations, fetchOrganization, renameOrganization } from '../api'
import { places } from '../places'
import { useAddOnPart, useAddOnSentences } from '../said'
import { switchAccount } from '../switch'
import { named, sentence } from '../words'
import MoveEverythingSection from './MoveEverythingSection.vue'
import PeopleSection from './PeopleSection.vue'

const organization = ref(null)
const invitations = ref([])
// Whether there may be open invitations that could not be read.
const unread = ref(false)
// Who is signed in, to say which row is theirs and what they may change;
// unread, no row says so and nothing is offered.
const user = ref(null)
const loading = ref(true)
const kept = useAddOnSentences('keptAtDeletion', user)
const deletionDialog = useAddOnPart('deletionDialog', user, DeleteModal)

// Whether they have another organization to go to, and whether all they have
// just came here, which the address says (see MoveEverythingSection).
const elsewhere = computed(() => places.value.length > 1)
const arrived = new URLSearchParams(globalThis.location.search).get('moved') === 'all'

const plan = computed(() => {
  const { plan: name, licenseType } = organization.value
  return licenseType ? `${named(name)} (${named(licenseType)})` : named(name)
})

const myRole = () => organization.value.members.find((m) => m.userId === user.value?.id)?.role

// As its people are managed: by its admins, and not where there is nobody to
// name it for.
const renames = computed(() => (organization.value.invitePeople || organization.value.members.length > 1) && myRole() === 'admin')
// What was typed, null for nothing: untouched, the field follows the server.
const draft = ref(null)
const name = computed({ get: () => draft.value ?? organization.value.name, set: (typed) => { draft.value = typed === organization.value.name ? null : typed } })
const changed = computed(() => draft.value !== null && draft.value.trim() !== organization.value.name)
const saving = ref(false)
const refused = ref('')
const { notifySuccess } = useToasts()

async function rename() {
  if (!changed.value) return
  saving.value = true
  refused.value = ''
  try {
    const saved = draft.value.trim()
    await renameOrganization(saved)
    // Said at once: a read that fails after it is no refusal of the name.
    organization.value = { ...organization.value, name: saved, unnamed: false }
    draft.value = null
    notifySuccess('Organization renamed')
    await refresh().catch(() => {})
  } catch (err) {
    refused.value = sentence(err.message)
  }
  saving.value = false
}

// The invitations are an admin's to read. While nobody can be invited their
// links are of no use, and nothing of them shows. Without a plan they are still
// there to take back.
async function readInvitations(org) {
  const mine = org.members.find((m) => m.userId === user.value?.id)
  unread.value = false
  if (mine?.role !== 'admin' || !org.invitePeople) return []
  try {
    return (await fetchInvitations()).invitations
  } catch {
    // Closed meanwhile, which the refusal said.
    unread.value = !closedAccount.value
    return []
  }
}

// Both at once on the page, so that the second never moves the first.
async function show(org) {
  invitations.value = await readInvitations(org)
  organization.value = org
}

const refresh = async () => show(await fetchOrganization())

// A plan was chosen in another tab, or ran out: the seats and the invitations
// are other ones by now.
watch(() => !!closedAccount.value, () => {
  if (organization.value) refresh().catch(() => { unread.value = !closedAccount.value })
})

// Tried again while the server is away; Try again is for an answer.
const { read, waiting } = useServerWait()

async function load() {
  loading.value = true
  organization.value = null
  const [org, who] = await Promise.all([
    read(() => fetchOrganization()).catch(() => null),
    read(() => fetchUser()).catch(() => null),
  ])
  user.value = who
  if (org && who) await show(org)
  loading.value = false
}
onMounted(load)

const { notifyError } = useToasts()
const confirming = ref(false)
const deleting = ref(false)

// Deleted, this account is closed: the app goes on in another.
async function remove() {
  confirming.value = false
  deleting.value = true
  try {
    await deleteOrganization(organization.value.name)
  } catch (e) {
    notifyError(e.message)
    deleting.value = false
    return
  }
  try {
    const accounts = await fetchAccounts()
    await switchAccount(accounts[0].accountId)
  } catch (e) {
    // It is deleted all the same: loading the app again moves them on, as
    // somebody with no organization of their own.
    console.error('Failed to switch after deleting the organization:', e)
    window.location.reload()
  }
}

// The button goes while it loads: the keyboard's place is kept on the panel.
const panel = useTemplateRef('panel')
async function retry() {
  const loaded = load()
  await nextTick()
  panel.value?.focus()
  await loaded
}
</script>
