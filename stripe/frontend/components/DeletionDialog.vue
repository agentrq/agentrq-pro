<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- What confirms the deletion of an account or an organization, in the place of
     AgentRQ's DeleteModal and with its props, slot and events. Who loses a
     subscription with it is told so, and can cancel it instead: both choices are
     in view at once, and the deletion is asked for once, as anywhere. -->
<template>
  <DeleteModal v-if="!subscriptions.length" :show="show" :title="title" :confirm-text="confirmText" :confirm-label="confirmLabel" @close="emit('close')" @confirm="emit('confirm')">
    <p v-if="loading" data-test="deletion-loading" role="status">Looking for a subscription that would end…</p>
    <p v-else-if="unread" data-test="deletion-unread" role="alert">
      Whether a subscription would end, and until when it is paid for, could not be read.
      <button type="button" data-test="deletion-retry" class="font-bold underline underline-offset-2 text-gray-900 dark:text-zinc-100" @click="load">Try again</button>
    </p>
    <slot />
  </DeleteModal>

  <ModalShell v-else :show="show" :title="title" danger large @close="emit('close')">
    <template #icon><svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" /></svg></template>

    <div ref="told" tabindex="-1" data-test="deletion-told" aria-live="polite" class="space-y-2 outline-none">
      <p class="font-semibold text-gray-900 dark:text-zinc-100">{{ lead(subscriptions) }}</p>
      <ul v-if="subscriptions.length > 1" class="list-disc pl-5 space-y-1">
        <li v-for="s in subscriptions" :key="s.organizationId" data-test="deletion-subscription"><span class="font-semibold text-gray-900 dark:text-zinc-100">{{ s.name }}</span>: {{ line(s) }}</li>
      </ul>
      <p v-if="!offers.length && canceled.length" data-test="deletion-after">{{ after(canceled) }} {{ takeBack(canceled, organizationId) }}</p>
    </div>
    <p v-for="e in errors" :key="e" data-test="deletion-error" role="alert" class="font-semibold text-red-600 dark:text-red-400">{{ e }}</p>

    <section v-if="offers.length" data-test="deletion-cancel" :class="CHOICE">
      <div class="flex flex-wrap items-center gap-2">
        <h4 :class="HEADING">{{ cancelLabel }}</h4>
        <span class="rounded-sm bg-gray-900 dark:bg-zinc-100 px-1.5 py-0.5 text-[10px] font-bold text-white dark:text-zinc-900">Recommended</span>
      </div>
      <p>{{ choice(offers) }} {{ after(offers) }}</p>
      <button type="button" data-test="deletion-cancel-button" :disabled="canceling" :class="PRIMARY_BUTTON" @click="cancel">{{ canceling ? 'Cancelling…' : cancelLabel }}</button>
    </section>

    <section data-test="deletion-now" :class="CHOICE">
      <h4 :class="HEADING">Delete now</h4>
      <slot />
      <label class="block">
        <span class="block text-[12px] mb-1.5">Type <span class="font-semibold text-gray-900 dark:text-white">{{ confirmText }}</span> to confirm.</span>
        <input v-model="typed" data-test="confirm-text" type="text" autocomplete="off" spellcheck="false" :aria-label="`Type ${confirmText} to confirm`" :class="FIELD" />
      </label>
      <button type="button" data-test="deletion-confirm" :disabled="canceling || typed !== confirmText" :class="DANGER_BUTTON" @click="emit('confirm')">{{ confirmLabel }}</button>
    </section>

    <template #footer>
      <!-- Not "Cancel", which here is what is done to the subscription. -->
      <button type="button" data-test="deletion-close" :class="CANCEL_BUTTON" @click="emit('close')">Close</button>
    </template>
  </ModalShell>
</template>

<script setup>
import { computed, nextTick, onMounted, ref, useTemplateRef, watch } from 'vue'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import { CANCEL_BUTTON, DANGER_BUTTON, FIELD, PRIMARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { cancelFounded, fetchFounded } from '../api'
import { after, cancels, choice, lead, line, takeBack } from '../deletion'

const CHOICE = 'space-y-3 rounded-sm border border-gray-200 dark:border-zinc-700 p-4'
const HEADING = 'text-sm font-bold text-gray-900 dark:text-zinc-100'

const props = defineProps({
  show: Boolean,
  title: { type: String, required: true },
  confirmText: { type: String, required: true },
  confirmLabel: { type: String, required: true },
  // The organization that is deleted alone; without it, all that the person
  // founded go with their account.
  organizationId: { type: String, default: '' },
})
const emit = defineEmits(['close', 'confirm'])

const read = ref([])
const loading = ref(true)
const unread = ref(false)
const typed = ref('')
const errors = ref([])
const canceling = ref(false)
const told = useTemplateRef('told')

const subscriptions = computed(() => read.value.filter((s) => !props.organizationId || s.organizationId === props.organizationId))
const offers = computed(() => subscriptions.value.filter((s) => s.standing === 'runs'))
const canceled = computed(() => subscriptions.value.filter((s) => s.standing === 'canceled'))
const cancelLabel = computed(() => cancels(offers.value, subscriptions.value.length))

// Of two reads the later one counts, whichever is answered last.
let asked = 0
async function load() {
  const mine = ++asked
  loading.value = true
  unread.value = false
  try {
    const { subscriptions: now } = await fetchFounded()
    if (mine === asked) read.value = now
  } catch {
    // What was read before still stands: the server compares the date anyway.
    if (mine === asked) unread.value = true
  }
  if (mine === asked) loading.value = false
}
// Before it opens too, so that the dialog need not change as it is read.
onMounted(load)
watch(() => props.show, (shows) => {
  typed.value = ''
  errors.value = []
  if (shows && !canceling.value) load()
})

async function cancel() {
  canceling.value = true
  errors.value = []
  asked++ // An answer from before this says the old state.
  const several = subscriptions.value.length > 1
  for (const s of offers.value) {
    try {
      const { until } = await cancelFounded(s.organizationId, s.until)
      read.value = read.value.map((o) => (o.organizationId === s.organizationId ? { ...o, standing: 'canceled', until, waits: false } : o))
    } catch (e) {
      errors.value.push(several ? `${s.name}: ${e.message}` : e.message)
    }
  }
  if (errors.value.length) await load()
  canceling.value = false
  // The button they pressed may be gone.
  await nextTick()
  told.value?.focus()
}
</script>
