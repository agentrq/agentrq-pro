<!--
  Copyright 2027 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Moves everything the person has in this organization to another of theirs.
     What happens, and what stays, is said before they type its name. The server
     goes on by itself, so the page only follows it, here or opened again. -->
<template>
  <section data-test="move-everything" aria-labelledby="move-everything" class="pt-6 border-t border-gray-100 dark:border-zinc-800/50 space-y-3">
    <h2 id="move-everything" class="text-[10px] font-bold text-gray-400 dark:text-zinc-500 uppercase tracking-widest">Move everything to another organization</h2>

    <p v-if="movingTo" ref="progress" data-test="move-everything-progress" role="status" tabindex="-1" class="text-xs text-gray-700 dark:text-zinc-300 outline-none">
      Your agents are being stopped, and everything then moves to <span class="font-semibold break-words">{{ movingTo }}</span>. You can close this page: it goes on by itself.
    </p>

    <form v-else class="space-y-3" @submit.prevent="ask()">
      <p id="move-everything-help" :class="HELP">All your workspaces, your supervisor and your machines go to another organization you are in. You stay a member here, with an empty account.</p>
      <div class="flex flex-col sm:flex-row gap-2">
        <select v-model="to" data-test="move-everything-to" required aria-label="Organization to move everything to" :disabled="busy"
                aria-describedby="move-everything-help" :class="['min-w-0 sm:flex-1', fieldClass(refusals.length > 0)]" @change="refusals = []">
          <option value="" disabled>Choose an organization</option>
          <option v-for="p in others" :key="p.accountId" :value="p.accountId">{{ p.name }}</option>
        </select>
        <button type="submit" data-test="move-everything-look" :disabled="!to || busy" :class="['whitespace-nowrap', SECONDARY_BUTTON]">{{ busy ? 'One moment…' : 'Continue' }}</button>
      </div>
      <div v-if="refusals.length" data-test="move-everything-refused" role="alert" class="space-y-1">
        <p v-for="why in refusals" :key="why" :class="ERROR">{{ why }}</p>
      </div>
    </form>

    <DeleteModal :show="!!plan" title="Move everything?" :confirm-text="plan?.name" confirm-label="Move everything" @close="plan = null" @confirm="start">
      <template #icon><svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M17 8l4 4m0 0l-4 4m4-4H3" /></svg></template>
      <template v-if="plan">
        <p v-if="plan.failed" data-test="move-everything-changed" role="alert" class="text-black dark:text-white font-semibold">Nothing was moved. {{ plan.failed }} This is what would be merged now.</p>
        <p data-test="move-everything-goes">{{ plan.workspaces }}, archived ones and forks too, and all else that is yours here move to <span class="text-black dark:text-white font-semibold break-words">{{ plan.name }}</span>. Your supervisor becomes the one there.</p>
        <MergesList :merges="plan.merges" :apart="plan.apart" />
        <div data-test="move-everything-machines">
          <p><span class="text-black dark:text-white font-semibold">All your agents stop.</span> After the move you have to start them again yourself.<template v-if="plan.closed || plan.machines.length"> Your machines come along{{ plan.closed ? '.' : ':' }}</template></p>
          <ul v-if="plan.machines.length" class="mt-1 list-disc pl-5 max-h-32 overflow-y-auto" tabindex="0" aria-label="Your machines">
            <li v-for="m in plan.machines" :key="m.id" class="break-words">{{ m.name || m.hostname }}, {{ m.online ? amount(m.sessions ?? 0, 'agent') : 'offline' }}</li>
          </ul>
        </div>
        <p>An agent or app you connected by hand, with a token, stops too. It needs a new token afterwards.</p>
        <p v-if="plan.losesGitLab" data-test="move-everything-gitlab">Your GitLab connection here is removed, as you have one there already. Git Sync uses that one from then on, so it has to reach the same projects.</p>
        <div v-if="plan.staying.length" data-test="move-everything-stays">
          <p>What belongs to others too stays in this organization:</p>
          <dl class="mt-1 max-h-40 overflow-y-auto space-y-1" tabindex="0" aria-label="What stays">
            <div v-for="s in plan.staying" :key="s.title">
              <dt class="inline font-semibold text-black dark:text-white">{{ s.title }}:</dt>
              {{ ' ' }}<dd class="inline break-words">{{ s.names.join(', ') }}</dd>
            </div>
          </dl>
        </div>
      </template>
    </DeleteModal>
  </section>
</template>

<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, useTemplateRef } from 'vue'
import { fetchMachines, fetchWorkspaces } from '../../../agentrq/frontend/src/api'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import { closedAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import { ERROR, HELP, SECONDARY_BUTTON, fieldClass } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToAccount } from '../account'
import { fetchMove, moveEverything, previewMove } from '../api'
import { places } from '../places'
import { forgetMerged, keepMerged } from '../merged'
import { amount, sentence } from '../words'
import MergesList from './MergesList.vue'

// How often the page asks how far the move is.
const EVERY_MS = 1000

// The account worked on, which everything leaves.
const props = defineProps({ accountId: { type: String, required: true } })

const others = computed(() => places.value.filter((p) => p.accountId !== props.accountId))
const nameOf = (id) => others.value.find((p) => p.accountId === id)?.name || 'the other organization'

const to = ref('')
const busy = ref(false)
const refusals = ref([])
// What the person is asked to confirm, null while they are not.
const plan = ref(null)

// What the person last said yes to: where to, and the merges as they saw them.
let agreed = null
// What the add-ons say of them is not what the server compares.
const compared = (merges) => JSON.stringify(merges.map(({ says, ...m }) => m))

// Shows what would happen. why is what the server said as it did not move, which
// the person reads. If other workspaces would be merged by now, they are asked
// again with the new list.
async function ask(why = '') {
  busy.value = true
  refusals.value = []
  try {
    // Without a plan the lists are closed, and the move is not.
    const closed = !!closedAccount.value
    const [preview, { machines }, { workspaces }] = await Promise.all([previewMove(to.value), ...(closed ? [{}, {}] : [fetchMachines(), fetchWorkspaces(true)])])
    const changed = !!why && compared(preview.merges) !== compared(agreed.merges)
    if (preview.refusals.length) refusals.value = preview.refusals.map(sentence)
    else if (why && !changed) refusals.value = [sentence(why)]
    else plan.value = { ...preview, failed: why && sentence(why), closed, machines: machines || [], workspaces: closed ? 'All your workspaces' : amount((workspaces || []).length, 'workspace') }
  } catch (err) {
    refusals.value = [sentence(why || err.message)]
  }
  busy.value = false
}

const movingTo = ref('')
const progress = useTemplateRef('progress')

async function start() {
  const { name, merges } = plan.value
  agreed = { merges }
  plan.value = null
  busy.value = true
  try {
    await moveEverything(to.value, name, merges)
  } catch (err) {
    // A server that refuses it says so. Without that it may have begun, and all
    // may be there by now.
    if (err.status < 500) return ask(err.message)
    if ((await fetchMove().catch(() => null))?.state !== 'stopping') {
      refusals.value = [`${sentence(err.message)} Everything may have moved all the same: look at your workspaces in both organizations before you try again.`]
      busy.value = false
      return
    }
  }
  keepMerged(to.value, merges.map((m) => m.name))
  busy.value = false
  movingTo.value = name
  await nextTick()
  // The dialog and the form are gone: the keyboard's place is kept.
  progress.value?.focus()
  follow(to.value)
}

let timer = 0
let left = false
onUnmounted(() => {
  left = true
  clearTimeout(timer)
})

// A refusal, which the next answer would be too: the account was changed in
// another tab, or the person is in the organization no more.
const lasting = (err) => err.status >= 400 && err.status < 500 && err.status !== 408 && err.status !== 429

// Asks until it has moved or failed. A server that is away, as in an update,
// goes on once it is back, and so does the page.
function follow(account) {
  if (left) return
  timer = setTimeout(async () => {
    const move = await fetchMove().catch((err) => (lasting(err) ? { state: 'failed', why: 'This page can no longer follow the move. Load it again to see where it is' } : null))
    if (left) return
    if (!move || move.state === 'stopping') return follow(account)
    if (move.state === 'failed') {
      movingTo.value = ''
      forgetMerged()
      if (agreed) return ask(move.why)
      refusals.value = [sentence(move.why)]
      return
    }
    await goToAccount(account, { page: '/settings?tab=addon-authn-organization&moved=all' })
  }, EVERY_MS)
}

// One that runs already, started here or in another tab, or that failed while
// nobody looked.
onMounted(async () => {
  const move = await fetchMove().catch(() => null)
  if (left || !move) return
  if (move.state === 'stopping') {
    movingTo.value = nameOf(move.accountId)
    follow(move.accountId)
  } else if (move.state === 'failed') {
    refusals.value = [sentence(move.why)]
  }
})
</script>
