<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- One email from an admin to whose organization it is: a text to change, how
     it will look, and Send. -->
<template>
  <ModalShell show large teleport anchored data-test="letter" :title="`Write to ${lead.name || lead.email}`" @close="close">
    <LoadingState v-if="!letter && !error" class="py-8" />
    <template v-else-if="letter">
      <p data-test="letter-to" class="text-xs/5 text-quiet break-words">To {{ letter.email }}{{ letter.organization && `, about ${letter.organization}` }}.</p>
      <p v-if="letter.unsubscribed" role="alert" data-test="letter-unsubscribed" :class="WARNING">{{ letter.email }} unsubscribed from these emails, and cannot be written to from here.</p>
      <template v-else>
        <p v-if="recently(letter.contactedAt)" role="alert" data-test="letter-again" :class="WARNING">They were contacted {{ doneSays(letter.contactedAt, letter.contactedBy, admins) }}, less than 14 days ago.</p>
        <p v-else-if="letter.contactedAt" data-test="letter-last" class="text-xs/5 text-quiet">Last contacted {{ doneSays(letter.contactedAt, letter.contactedBy, admins) }}.</p>
        <SegmentedControl :model-value="html ? 'preview' : 'text'" :options="VIEWS" aria-label="The email" @update:model-value="show" />
        <!-- Sandboxed with no allowance: the email runs nothing and opens nothing here. -->
        <iframe v-if="html" data-test="letter-preview" title="The email as they will see it" sandbox="" :srcdoc="html" class="block w-full h-[28rem] max-h-[60vh] rounded-lg border border-gray-200 dark:border-zinc-700 bg-white" />
        <template v-else>
          <FormField v-slot="{ id, describedBy, invalid }" label="Subject" :error="wrong.subject">
            <input :id="id" v-model="draft.subject" data-test="letter-subject" type="text" maxlength="200" :aria-describedby="describedBy" :aria-invalid="invalid" :class="fieldClass(invalid)" />
          </FormField>
          <FormField v-slot="{ id, describedBy, invalid }" label="Text" :error="wrong.body" description="{{name}} becomes their first name, here and in the subject; without a name that can be used, “Hi {{name}},” is “Hi,”. An empty line starts a new paragraph. A last paragraph of the form “Label: address on this server” becomes a button. The company, its address and the link to unsubscribe are added below.">
            <textarea :id="id" v-model="draft.body" data-test="letter-body" rows="12" maxlength="10000" :aria-describedby="describedBy" :aria-invalid="invalid" :class="fieldClass(invalid)" />
          </FormField>
          <FormField v-slot="{ id, describedBy, invalid }" label="Copy to (BCC)" :error="wrong.bcc" optional description="Email addresses, with commas between them. The person does not see them.">
            <input :id="id" v-model="draft.bcc" data-test="letter-bcc" type="text" inputmode="email" autocomplete="off" :aria-describedby="describedBy" :aria-invalid="invalid" :class="fieldClass(invalid)" />
          </FormField>
        </template>
      </template>
    </template>
    <p v-if="error" role="alert" data-test="letter-error" :class="ERROR">{{ error }}</p>
    <template #footer>
      <button type="button" data-test="letter-cancel" :disabled="sending" :class="CANCEL_BUTTON" @click="close">{{ letter && !letter.unsubscribed ? 'Cancel' : 'Close' }}</button>
      <button v-if="!letter && error" type="button" data-test="letter-retry" :class="SECONDARY_BUTTON" @click="load">Try again</button>
      <button v-if="letter && !letter.unsubscribed" type="button" data-test="letter-send" :disabled="busy || !draft.subject.trim() || !draft.body.trim()" :class="PRIMARY_BUTTON" @click="send">{{ sending ? 'Sending…' : 'Send email' }}</button>
    </template>
  </ModalShell>
</template>

<script setup>
import { computed, reactive, ref } from 'vue'
import FormField from '../../../agentrq/frontend/src/components/FormField.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import { CANCEL_BUTTON, ERROR, fieldClass, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchLetter, previewLetter, sendLetter } from '../adminApi'
import { doneSays, recently } from '../followUp'

const WARNING = 'p-3 rounded-sm bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-xs/5 text-amber-800 dark:text-amber-200 break-words'
const VIEWS = [{ value: 'text', label: 'Text' }, { value: 'preview', label: 'Preview' }]

// drafts keeps what is typed by the organization's id, past a close.
const props = defineProps({ lead: { type: Object, required: true }, admins: { type: Array, default: null }, drafts: { type: Object, required: true } })
const emit = defineEmits(['close', 'sent', 'stale', 'signed-out'])
// One that is on no list is written to as such: subscribed since, it is refused.
const found = !!props.lead.standing
// The server's email to begin with, null until it is read.
const letter = ref(null)
const draft = ref(null)
// How it looks, '' while the text is shown.
const html = ref('')
const error = ref('')
// What is wrong with a field, by its name.
const wrong = ref({})
const previewing = ref(false)
const sending = ref(false)
const busy = computed(() => previewing.value || sending.value)

// Not while it goes out: what came of it would be said nowhere.
function close() {
  if (!sending.value) emit('close')
}

async function load() {
  error.value = ''
  try {
    const got = await fetchLetter(props.lead.id, found)
    if (!got) return emit('signed-out')
    draft.value = props.drafts[props.lead.id] ??= reactive({ subject: got.subject, body: got.body, bcc: got.bcc })
    letter.value = got
  } catch (e) {
    failed(e)
  }
}

function failed(e) {
  html.value = ''
  if (e.field) wrong.value = { [e.field]: e.message }
  else error.value = e.message
}

async function show(view) {
  error.value = ''
  wrong.value = {}
  if (view === 'text') {
    html.value = ''
    return
  }
  previewing.value = true
  try {
    const got = await previewLetter(props.lead.id, { ...draft.value, ...(found && { found }) })
    if (!got) return emit('signed-out')
    html.value = got.html
  } catch (e) {
    failed(e)
  } finally {
    previewing.value = false
  }
}

async function send() {
  error.value = ''
  wrong.value = {}
  sending.value = true
  try {
    const lead = await sendLetter(props.lead.id, { ...draft.value, contactedAt: letter.value.contactedAt, ...(found && { found }) })
    if (!lead) return emit('signed-out')
    emit('sent', lead)
  } catch (e) {
    failed(e)
    // Somebody was first, or they unsubscribed: it is asked anew, with that said.
    if (e.status === 409 || e.status === 404) {
      emit('stale')
      const got = await fetchLetter(props.lead.id, found).catch(() => null)
      if (got) letter.value = got
    }
  } finally {
    sending.value = false
  }
}

load()
</script>
