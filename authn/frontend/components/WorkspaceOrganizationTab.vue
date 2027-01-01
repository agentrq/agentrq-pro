<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The Organization tab of a workspace's settings: moves the workspace to
     another organization of the person's. There for who is in several. -->
<template>
  <div data-test="workspace-organization" class="space-y-6 animate-in fade-in slide-in-from-bottom-2 duration-300">
    <p v-if="isFork" data-test="move-fork" :class="HELP">A fork moves with the workspace it was made from. Move that one.</p>

    <form v-else class="space-y-6" @submit.prevent="confirming = true">
      <div class="space-y-2">
        <label for="move-organization" :class="LABEL">Move to another organization</label>
        <select id="move-organization" v-model="to" data-test="move-organization" required :disabled="moving" :aria-describedby="refused ? 'move-error' : 'move-help'"
                :class="fieldClass(!!refused)" @change="refused = ''">
          <option value="" disabled>Choose an organization</option>
          <option v-for="p in others" :key="p.accountId" :value="p.accountId">{{ p.name }}</option>
        </select>
        <p v-if="refused" id="move-error" data-test="move-error" role="alert" :class="ERROR">{{ refused }}</p>
        <p id="move-help" :class="HELP">The workspace goes with its tasks, messages, files, memory and forks, and is no longer in this organization. As here, only you see it there until you share it with a team.</p>
      </div>
      <div class="flex justify-end">
        <button type="submit" data-test="move-workspace" :disabled="!to || moving" :class="PRIMARY_BUTTON">{{ moving ? 'Moving…' : 'Move workspace' }}</button>
      </div>
    </form>

    <DeleteModal :show="confirming" title="Move this workspace?" confirm-label="Move workspace" @close="confirming = false" @confirm="move">
      <template #icon><svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M17 8l4 4m0 0l-4 4m4-4H3" /></svg></template>
      <p>It moves to <span data-test="move-target" class="text-black dark:text-white font-semibold">{{ target }}</span> with its forks.</p>
      <p>What belongs to this organization stays here: its machine, skills, Pano docs, event triggers, workflow steps, Slack channel, Git Sync, shared websites, teams and projects. Moving it back does not bring these back.</p>
      <p>Afterwards, connect its agent again and turn its browser notifications on again. Tasks its agent is working on start over.</p>
    </DeleteModal>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { fetchUser } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import { ERROR, HELP, LABEL, PRIMARY_BUTTON, fieldClass } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToAccount } from '../account'
import { moveWorkspace } from '../api'
import { places } from '../places'
import { sentence } from '../words'

const props = defineProps({
  workspaceId: { type: String, required: true },
  isFork: Boolean,
})

// The account worked on, null until it is read: nothing is offered before, as
// one of them is where the workspace is.
const here = ref(null)
const refused = ref('')
onMounted(async () => {
  try {
    const user = await fetchUser()
    here.value = user.accountId || user.id
  } catch (err) {
    refused.value = sentence(err.message)
  }
})
const others = computed(() => (here.value ? places.value.filter((p) => p.accountId !== here.value) : []))

const to = ref('')
const target = computed(() => others.value.find((p) => p.accountId === to.value)?.name)
const confirming = ref(false)
const moving = ref(false)

async function move() {
  confirming.value = false
  moving.value = true
  refused.value = ''
  try {
    await moveWorkspace(props.workspaceId, to.value)
  } catch (err) {
    refused.value = sentence(err.message)
    moving.value = false
    return
  }
  // It is gone from here: the app goes on where it is now. Named as moved for
  // supervisor.js, as it may be that account's first.
  await goToAccount(to.value, { page: `/workspaces/${props.workspaceId}?moved=${props.workspaceId}` })
}
</script>
