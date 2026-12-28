<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- A change of the subscription, with what it costs before anything is charged.
     The amount on the button is the one that is charged: if it is another one
     by then, the server refuses and it is shown anew. -->
<template>
  <ModalShell show wide teleport :title="title" @close="close">
    <div data-test="billing-change" class="space-y-3 text-pretty" aria-live="polite">
      <p v-if="error" role="alert" data-test="billing-change-error" class="text-red-600 dark:text-red-400">{{ error }}</p>
      <p v-if="asking">Asking Stripe what it costs…</p>
      <template v-else-if="quote"><p v-for="line in changeSays(billing, change, quote, currency)" :key="line">{{ line }}</p></template>
    </div>
    <template #footer>
      <button type="button" data-test="billing-change-cancel" :class="CANCEL_BUTTON" :disabled="saving" @click="close">{{ quote || asking ? 'Cancel' : 'Close' }}</button>
      <button v-if="quote || asking" type="button" data-test="billing-change-confirm" :class="PRIMARY_BUTTON" :disabled="!quote || saving" @click="confirm">{{ quote && costsNow(quote) ? `Change and pay ${pays(quote.due, quote.dueTaxed)}` : 'Change' }}</button>
    </template>
  </ModalShell>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import { CANCEL_BUTTON, PRIMARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { makeChange, quoteChange, refused } from '../api'
import { changeSays, costsNow } from '../billing'
import { pays } from '../money'

const props = defineProps({
  title: { type: String, required: true },
  billing: { type: Object, required: true },
  // { planId, period, extraAgents, seats }; without seats they stay as many.
  change: { type: Object, required: true },
  // What they pay in, '' for US dollars.
  currency: { type: String, default: '' },
})
// changed says { payUrl, atOnce }. close says whether the page may be 'old' by
// now, or it is 'unsure' whether the change was made; '' for neither.
const emit = defineEmits(['changed', 'close'])

const quote = ref(null)
const asking = ref(false)
const saving = ref(false)
const error = ref('')
let seen = ''

function close() {
  if (!saving.value) emit('close', seen)
}

async function ask() {
  asking.value = true
  quote.value = null
  try {
    quote.value = await quoteChange(props.change)
  } catch (e) {
    error.value = e.message
    // Somebody joined, say: the page behind shows what is no more.
    if (refused(e)) seen ||= 'old'
  }
  asking.value = false
}

async function confirm() {
  saving.value = true
  error.value = ''
  try {
    const { payUrl } = await makeChange(props.change, quote.value)
    emit('changed', { payUrl, atOnce: quote.value.atOnce })
    return
  } catch (e) {
    saving.value = false
    error.value = e.message
    // Something is another way than it was shown: look at it again.
    if (e.status === 409) {
      seen ||= 'old'
      return ask()
    }
    // It may have been made: asked again as it is, it could be paid twice.
    quote.value = null
    seen = refused(e) ? 'old' : 'unsure'
  }
}

onMounted(ask)
</script>
