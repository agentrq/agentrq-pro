<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The end of the Free plan, for all that have it or for one: a date, which
     can be moved and taken back until it has come. -->
<template>
  <div v-if="error" class="space-y-4">
    <p data-test="free-error" role="alert" :class="ERROR">{{ error }}</p>
    <button type="button" data-test="free-retry" :class="SECONDARY_BUTTON" @click="load">Try again</button>
  </div>
  <LoadingState v-else-if="!free" class="py-8" :label="waiting ? SERVER_AWAY : undefined" />

  <SettingsPanel v-else ref="panel" tabindex="-1" data-test="free-ending" :title="`End of ${plan.name}`" :help="`After it, an organization has no plan until it subscribes. Its data stays for as long as it has none. ${MAIL[free.mail]}`" @submit="ask">
    <SettingsCategory title="Set a date">
      <SettingRow id="free-who" label="For">
        <SegmentedControl v-model="who" :options="whom" aria-label="For" @update:model-value="problems = {}" />
      </SettingRow>
      <SettingRow v-if="who === 'one'" id="free-email" label="Email address" help="Of an admin of the organization." :error="problems.email">
        <template #default="f">
          <div class="flex flex-wrap gap-2">
            <input :id="f.id" v-model="email" type="email" autocomplete="off" :aria-invalid="f.invalid || undefined" :aria-describedby="f.describedBy" :class="fieldClass(f.invalid)" class="max-w-sm" @input="forget" @keydown.enter.prevent="find" />
            <button type="button" data-test="free-find" :disabled="busy" :class="SECONDARY_BUTTON" @click="find">Find</button>
          </div>
          <div v-if="found" role="radiogroup" aria-label="Organization" class="mt-2">
            <label v-for="o in found" :key="o.id" data-test="free-found" class="flex items-center gap-2.5 min-h-11 text-sm/6 text-ink cursor-pointer">
              <input v-model="chosen" type="radio" name="free-organization" :value="o.id" class="accent-gray-900 dark:accent-white" />
              <span class="min-w-0 break-words">{{ o.name }}<span class="text-quiet">{{ o.endsAt ? `, ends on ${when(o.endsAt)}` : ', no date' }}</span></span>
              <button v-if="o.endsAt" type="button" data-test="free-keep-one" :class="COMPACT_SECONDARY_BUTTON" @click="keep({ organizationId: o.id }, o.name)">Take back</button>
            </label>
          </div>
        </template>
      </SettingRow>
      <SettingRow id="free-at" label="Ends on" help="At least 7 days from now, in your time." :error="problems.endsAt">
        <template #default="f">
          <div :id="f.id" role="group" tabindex="-1" aria-label="Ends on" :aria-describedby="f.describedBy" :class="fieldClass(f.invalid)" class="max-w-xs">
            <DateTimeInput v-model="at" :min="local(Date.now() + WEEK)" @update:model-value="delete problems.endsAt" />
          </div>
        </template>
      </SettingRow>
    </SettingsCategory>
    <SettingsCategory title="Dates that are set" :help="free.endings.length ? '' : 'None so far.'">
      <ul v-if="free.endings.length">
        <li v-for="e in free.endings" :key="e.endsAt" data-test="free-date" class="py-2 flex flex-wrap items-center gap-x-6 gap-y-2">
          <div class="min-w-0 flex-1 basis-56">
            <p class="text-sm/6 font-medium text-ink">{{ when(e.endsAt) }}</p>
            <p class="text-xs/5 text-quiet">{{ plural(e.organizations, 'organization') }}{{ free.mail && e.untold ? `, ${e.untold === e.organizations ? '' : `${e.untold.toLocaleString('en-US')} of them `}not told by email yet` : '' }}</p>
          </div>
          <div class="flex gap-2 shrink-0">
            <button type="button" data-test="free-move" :class="COMPACT_SECONDARY_BUTTON" @click="move(e)">Change</button>
            <button type="button" data-test="free-keep" :class="COMPACT_SECONDARY_BUTTON" @click="keep({ was: e.endsAt }, plural(e.organizations, 'organization'))">Take back</button>
          </div>
        </li>
      </ul>
    </SettingsCategory>
    <template #actions>
      <button type="button" data-test="free-cancel" :class="CANCEL_BUTTON" @click="emit('close')">Cancel</button>
      <button type="submit" data-test="free-set" :disabled="!at || busy" :class="PRIMARY_BUTTON">Set date</button>
    </template>
  </SettingsPanel>

  <ModalShell :show="!!asking" wide :title="asking?.endsAt ? `End ${plan.name} for ${asking.name}?` : `Keep ${plan.name} for ${asking?.name}?`" @close="close">
    <div data-test="free-asking" class="space-y-3 text-sm/6 text-quiet text-pretty">
      <template v-if="asking.endsAt">
        <p>The plan ends on {{ when(asking.endsAt) }}. After that there is no plan until somebody subscribes. Nothing is deleted while there is none.</p>
        <p v-if="replaced">{{ plural(replaced, 'organization') }} {{ replaced === 1 ? 'has' : 'have' }} a date already, which this one replaces.</p>
        <p>{{ free.mail ? 'Every admin gets an email now. Where the first one cannot be sent, the plan ends later: 7 days after one was.' : 'This server sends no email, so nobody is told by one. The Billing page shows the date.' }}</p>
      </template>
      <p v-else>The plan goes on without an end.{{ free.mail ? ' Every admin who was told of the date gets an email.' : '' }}</p>
      <p v-if="failed" role="alert" :class="ERROR">{{ failed }}</p>
    </div>
    <template #footer>
      <button type="button" :class="CANCEL_BUTTON" @click="close">Cancel</button>
      <button type="button" data-test="free-confirm" :disabled="busy" :class="PRIMARY_BUTTON" @click="save">{{ asking.endsAt ? 'Set date' : 'Take date back' }}</button>
    </template>
  </ModalShell>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import DateTimeInput from '../../../agentrq/frontend/src/components/DateTimeInput.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import SettingRow from '../../../agentrq/frontend/src/components/SettingRow.vue'
import SettingsCategory from '../../../agentrq/frontend/src/components/SettingsCategory.vue'
import SettingsPanel from '../../../agentrq/frontend/src/components/SettingsPanel.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { withClock } from '../../../agentrq/frontend/src/composables/useTimeFormat'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { CANCEL_BUTTON, COMPACT_SECONDARY_BUTTON, ERROR, fieldClass, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToField } from '../../../agentrq/frontend/src/utils/forms'
import { endFree, fetchFree, findFree } from '../adminApi'
import { plural } from '../money'

const props = defineProps({ plan: { type: Object, required: true } })
const emit = defineEmits(['close', 'signedOut'])

const WEEK = 7 * 24 * 60 * 60 * 1000
const SEEN_AFTER = 3000
const MAIL = {
  true: 'Every admin gets an email at once, and again 7 days and 1 day before.',
  false: 'This server sends no email, so nobody is told by one: the date is only on their Billing page.',
}
const { addToast } = useToasts()
const { read, waiting } = useServerWait()

const free = ref(null)
const error = ref('')
// 'all', 'one', or 'date' for those that end at moved.
const who = ref('all')
const moved = ref(null)
const email = ref('')
// The organizations of that address, null until it was looked for.
const found = ref(null)
const chosen = ref('')
const at = ref('')
const problems = ref({})
// What a dialog asks: { endsAt, organizationId, was, name }.
const asking = ref(null)
const failed = ref('')
const busy = ref(false)
const panel = ref(null)

const everybody = computed(() => (free.value.organizations === 1 ? 'the only organization' : `all ${free.value.organizations.toLocaleString('en-US')} organizations`))
const whom = computed(() => [
  { value: 'all', label: `All (${free.value.organizations.toLocaleString('en-US')})` }, { value: 'one', label: 'One organization' },
  ...(moved.value ? [{ value: 'date', label: `Those on ${day(moved.value.endsAt)}` }] : []),
])
// How many of those a new date is for have one.
const replaced = computed(() => (who.value === 'all' ? free.value.endings.reduce((n, e) => n + e.organizations, 0) : 0))

const day = (t) => new Date(t).toLocaleDateString('en-US', { month: 'short', day: 'numeric' })
const when = (t) => new Date(t).toLocaleString('en-US', withClock({ year: 'numeric', month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }))
/** A time as DateTimeInput has it, on this browser's clock. */
const local = (t) => {
  const d = new Date(t)
  return new Date(d - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

async function load() {
  error.value = ''
  try {
    const answer = await read(fetchFree)
    if (!answer) return emit('signedOut')
    free.value = answer
  } catch (e) {
    error.value = e.message
  }
}
load()

function forget() {
  found.value = null
  chosen.value = ''
  delete problems.value.email
}

async function refuse(at) {
  problems.value = at
  await nextTick()
  goToField(at.email ? 'free-email' : 'free-at')
}

async function find() {
  if (busy.value) return
  const typed = email.value.trim()
  // An answer for an address that was changed since names somebody else.
  const late = () => typed !== email.value.trim()
  if (!typed) return refuse({ email: 'Type an email address.' })
  busy.value = true
  try {
    const answer = await findFree(typed)
    if (!answer) return emit('signedOut')
    if (late()) return
    if (!answer.organizations.length) return refuse({ email: 'They are an admin of no organization that has this plan.' })
    found.value = answer.organizations
    chosen.value = answer.organizations[0].id
    problems.value = {}
  } catch (e) {
    if (!late()) return refuse({ email: e.message })
  } finally {
    busy.value = false
  }
}

function move(ending) {
  moved.value = ending
  who.value = 'date'
  at.value = local(ending.endsAt)
  problems.value = {}
  goToField('free-at')
}

function ask() {
  const endsAt = new Date(at.value).toISOString()
  if (who.value === 'all') asking.value = { endsAt, name: everybody.value }
  else if (who.value === 'date') asking.value = { endsAt, was: moved.value.endsAt, name: plural(moved.value.organizations, 'organization') }
  else if (!chosen.value) return refuse({ email: 'Find the organization first.' })
  else asking.value = { endsAt, organizationId: chosen.value, name: found.value.find((o) => o.id === chosen.value).name }
}

const keep = (which, name) => { asking.value = { ...which, name } }

async function close() {
  asking.value = null
  failed.value = ''
  await nextTick()
  panel.value?.$el.focus({ preventScroll: true })
}

async function save() {
  const { endsAt } = asking.value
  busy.value = true
  failed.value = ''
  try {
    const answer = await endFree(asking.value)
    if (!answer) return emit('signedOut')
    free.value = answer
    addToast(...said(answer.changed, endsAt))
    lookAgain()
    who.value = 'all'
    moved.value = null
    at.value = email.value = ''
    forget()
    await close()
  } catch (e) {
    if (e.field === 'endsAt') {
      await close()
      return refuse({ endsAt: e.message })
    }
    failed.value = e.message
  } finally {
    busy.value = false
  }
}

const said = (n, endsAt) => {
  if (!n) return [`Nothing was changed: nobody there has the plan any more, or it ${endsAt ? 'ends then' : 'goes on'} already.`, 'info']
  return [endsAt ? `${props.plan.name} ends on ${day(endsAt)} for ${plural(n, 'organization')}.` : `${props.plan.name} goes on for ${plural(n, 'organization')}.`, 'success']
}

// The emails go after the answer: who was told by then is shown a moment later.
let again
function lookAgain() {
  clearTimeout(again)
  if (free.value.mail && free.value.endings.some((e) => e.untold)) {
    again = setTimeout(async () => { free.value = (await fetchFree().catch(() => null)) ?? free.value }, SEEN_AFTER)
  }
}
onBeforeUnmount(() => clearTimeout(again))
</script>
