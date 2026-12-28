<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The person's organization in the account's settings: its name, which its
     admins change, its plan and its people. Laid out as the Profile tab. -->
<template>
  <div ref="panel" data-test="settings-organization" tabindex="-1" class="outline-none space-y-8 animate-in fade-in slide-in-from-bottom-2 duration-300">
    <LoadingState v-if="loading" class="py-20" :label="waiting ? SERVER_AWAY : undefined" />

    <div v-else-if="!organization" data-test="organization-error" role="alert">
      <p :class="ERROR">Your organization could not be loaded.</p>
      <button type="button" data-test="organization-retry" :class="['mt-3', SECONDARY_BUTTON]" @click="retry">Try again</button>
    </div>

    <template v-else>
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
                     :account="user?.accountId || user?.id" :refresh="refresh" />
    </template>
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, ref, useTemplateRef } from 'vue'
import { fetchUser } from '../../../agentrq/frontend/src/api'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { ERROR, LABEL, PRIMARY_BUTTON, READONLY_FIELD, SECONDARY_BUTTON, fieldClass } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchInvitations, fetchOrganization, renameOrganization } from '../api'
import { named, sentence } from '../words'
import PeopleSection from './PeopleSection.vue'

const organization = ref(null)
const invitations = ref([])
// Whether there may be open invitations that could not be read.
const unread = ref(false)
// Who is signed in, to say which row is theirs and what they may change;
// unread, no row says so and nothing is offered.
const user = ref(null)
const loading = ref(true)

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
// links are of no use, and nothing of them shows.
async function readInvitations(org) {
  const mine = org.members.find((m) => m.userId === user.value?.id)
  unread.value = false
  if (mine?.role !== 'admin' || !org.invitePeople) return []
  try {
    return (await fetchInvitations()).invitations
  } catch {
    unread.value = true
    return []
  }
}

// Both at once on the page, so that the second never moves the first.
async function show(org) {
  invitations.value = await readInvitations(org)
  organization.value = org
}

const refresh = async () => show(await fetchOrganization())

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

// The button goes while it loads: the keyboard's place is kept on the panel.
const panel = useTemplateRef('panel')
async function retry() {
  const loaded = load()
  await nextTick()
  panel.value?.focus()
  await loaded
}
</script>
