<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The person's organization in the account's settings: its name, its plan
     and its people with their role, to read, and its deletion for who may.
     Laid out as the Profile tab, the deletion as the Danger Zone. -->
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
          <input id="organization-name" data-test="organization-name" :value="organization.name" :title="organization.name" type="text" readonly :class="READONLY_FIELD" />
        </div>
        <!-- With an add-on that has the plans, its own tab says it. -->
        <div v-if="organization.plan !== 'unknown'" class="space-y-2 min-w-0">
          <label for="organization-plan" :class="LABEL">Plan</label>
          <input id="organization-plan" data-test="organization-plan" :value="plan" type="text" readonly :class="READONLY_FIELD" />
        </div>
      </div>

      <section class="pt-6 border-t border-gray-100 dark:border-zinc-800/50 space-y-3" aria-labelledby="organization-people">
        <h2 id="organization-people" class="text-[10px] font-bold text-gray-400 dark:text-zinc-500 uppercase tracking-widest">People</h2>
        <!-- A team's members list, row for row. -->
        <ul class="divide-y divide-gray-100 dark:divide-zinc-800">
          <li v-for="m in organization.members" :key="m.userId" data-test="organization-member" class="py-2.5 flex items-center gap-3">
            <OwnerAvatar :owner="m" size="md" />
            <div class="flex-1 min-w-0">
              <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate" :title="m.name || m.email">{{ m.name || m.email }}<span v-if="m.userId === user?.id" class="ml-1 text-[11px] font-medium text-gray-400">(you)</span></p>
              <p v-if="m.name" class="text-[11px] text-gray-500 dark:text-zinc-400 truncate" :title="m.email">{{ m.email }}</p>
            </div>
            <span data-test="organization-role" class="w-16 shrink-0 text-right text-[11px] font-medium text-gray-500 dark:text-zinc-400">{{ named(m.role) }}</span>
          </li>
        </ul>
      </section>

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

      <DeleteModal :show="confirming" title="Delete this organization?" :confirm-text="organization.name" confirm-label="Delete organization"
                   @close="confirming = false" @confirm="remove">
        <p>Its workspaces, tasks, messages, files, memories, skills, Pano docs, machines and connections are deleted for good, agents on its machines that are online stop, and open invitations are taken back.</p>
        <!-- Only an add-on that has the plans sells any. -->
        <p v-if="organization.plan === 'unknown'" data-test="delete-organization-paid">A subscription of this organization ends today, and no money is paid back: time already paid for is lost.</p>
        <p>You then work in your other organization.</p>
      </DeleteModal>
    </template>
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, ref, useTemplateRef } from 'vue'
import { fetchUser } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import OwnerAvatar from '../../../agentrq/frontend/src/components/OwnerAvatar.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { DANGER_BUTTON, ERROR, LABEL, READONLY_FIELD, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { deleteOrganization, fetchOrganization, fetchOrganizations } from '../api'
import { switchAccount } from '../switch'

const organization = ref(null)
const loading = ref(true)

// A plan or a role as a person reads it: licensed is Licensed, admin is Admin.
const named = (word) => word.charAt(0).toUpperCase() + word.slice(1)
const plan = computed(() => {
  const { plan: name, licenseType } = organization.value
  return licenseType ? `${named(name)} (${named(licenseType)})` : named(name)
})

// Tried again while the server is away; Try again is for an answer.
const { read, waiting } = useServerWait()

async function load() {
  loading.value = true
  organization.value = await read(() => fetchOrganization()).catch(() => null)
  loading.value = false
}
onMounted(load)

// Who is signed in, to say which row is theirs; unread, no row says so.
const user = ref(null)
onMounted(async () => { user.value = await read(() => fetchUser()).catch(() => null) })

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
    const { accounts } = await fetchOrganizations()
    await switchAccount(accounts[0].accountId)
  } catch (e) {
    // It is deleted all the same: loading the app again moves on (LeaveDeleted).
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
