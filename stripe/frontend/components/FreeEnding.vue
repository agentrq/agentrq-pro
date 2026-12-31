<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The end of the Free plan, for all that have it or for one: a date, and one
     on which the data goes of who has no plan by then. Each can be moved and taken
     back until it has come. An organization can be exempt from both. -->
<template>
  <div v-if="error" class="space-y-4">
    <p data-test="free-error" role="alert" :class="ERROR">{{ error }}</p>
    <button type="button" data-test="free-retry" :class="SECONDARY_BUTTON" @click="load">Try again</button>
  </div>
  <LoadingState v-else-if="!free" class="py-8" :label="waiting ? SERVER_AWAY : undefined" />

  <SettingsPanel v-else ref="panel" tabindex="-1" data-test="free-ending" :title="`End of ${plan.name}`" :help="`After it, an organization has no plan until it subscribes. Its data stays, unless you set a date for that too. ${MAIL[free.mail]}`" @submit="ask">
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
              <input v-model="chosen" type="radio" name="free-organization" :value="o.id" :disabled="!canEnd(o)" class="accent-gray-900 dark:accent-white" />
              <span class="min-w-0 break-words">{{ o.name }}<span class="text-quiet">, {{ stands(o) }}</span></span>
              <button v-if="o.endsAt" type="button" data-test="free-keep-one" :class="COMPACT_SECONDARY_BUTTON" @click="takeBack({ organizationId: o.id }, o.name)">Take back</button>
              <button type="button" data-test="free-exempt" :class="COMPACT_SECONDARY_BUTTON" @click="exempt(o)">{{ isExempt(o) ? 'Exempt no more' : `Keep ${plan.name} for good` }}</button>
            </label>
          </div>
        </template>
      </SettingRow>
      <SettingRow v-if="!over" id="free-at" label="Ends on" help="At least 7 days from now, in your time." :error="problems.endsAt">
        <template #default="f">
          <div :id="f.id" role="group" tabindex="-1" aria-label="Ends on" :aria-describedby="f.describedBy" :class="fieldClass(f.invalid)" class="max-w-xs">
            <DateTimeInput v-model="at" :min="soonest" @update:model-value="delete problems.endsAt" />
          </div>
        </template>
      </SettingRow>
      <SettingRow id="free-data" label="Their data" :help="deletable ? 'After the end, of whoever has no plan by then. An email names the date, and another one comes 3 days before it.' : cannot">
        <SegmentedControl v-model="data" :options="[{ value: 'stays', label: 'Stays' }, { value: 'deleted', label: 'Is deleted', disabled: !deletable }]" aria-label="Their data" @update:model-value="delete problems.deletesAt" />
      </SettingRow>
      <SettingRow v-if="data === 'deleted'" id="free-gone" label="Deleted from" help="At least 14 days from now, and not before the end, in your time. It takes about a day for 1,000 organizations." :error="problems.deletesAt">
        <template #default="f">
          <div :id="f.id" role="group" tabindex="-1" aria-label="Deleted from" :aria-describedby="f.describedBy" :class="fieldClass(f.invalid)" class="max-w-xs">
            <DateTimeInput v-model="goneAt" :min="earliest" @update:model-value="delete problems.deletesAt" />
          </div>
        </template>
      </SettingRow>
    </SettingsCategory>
    <SettingsCategory title="Dates that are set" :help="free.endings.length ? '' : 'None so far.'">
      <ul v-if="free.endings.length">
        <li v-for="e in free.endings" :key="`${e.endsAt} ${e.deletesAt}`" data-test="free-date" class="py-2 flex flex-wrap items-center gap-x-6 gap-y-2">
          <div class="min-w-0 flex-1 basis-56">
            <p class="text-sm/6 font-medium text-ink">{{ when(e.endsAt) }}</p>
            <p class="text-xs/5 text-quiet">{{ dataSays(e) }}</p>
            <p class="text-xs/5 text-quiet">{{ manySay(e) }}</p>
          </div>
          <div class="flex gap-2 shrink-0">
            <button type="button" data-test="free-move" :class="COMPACT_SECONDARY_BUTTON" @click="move(e)">Change</button>
            <button type="button" data-test="free-keep" :class="COMPACT_SECONDARY_BUTTON" @click="takeBack({ was: e.endsAt, wasDeletes: e.deletesAt }, plural(e.organizations, 'organization'))">Take back</button>
          </div>
        </li>
      </ul>
    </SettingsCategory>
    <SettingsCategory v-if="free.ended.length || free.deleted" :title="`After ${plan.name}`" :help="free.deleted ? `The data of ${plural(free.deleted, 'organization')} was deleted.` : ''">
      <ul>
        <li v-for="e in free.ended" :key="e.deletesAt" data-test="free-over" class="py-2 flex flex-wrap items-center gap-x-6 gap-y-2">
          <div class="min-w-0 flex-1 basis-56">
            <p class="text-sm/6 font-medium text-ink">{{ dataSays(e) }}</p>
            <p class="text-xs/5 text-quiet">{{ manySay(e) }}</p>
          </div>
          <button type="button" data-test="free-over-move" :class="COMPACT_SECONDARY_BUTTON" @click="move(e)">{{ e.deletesAt ? 'Change' : 'Set date' }}</button>
        </li>
      </ul>
    </SettingsCategory>
    <SettingsCategory title="Organizations" :help="goingSays">
      <FreeList v-if="listed" :key="listed" :name="plan.name" @signed-out="emit('signedOut')" />
      <button v-else type="button" data-test="free-show" :class="SECONDARY_BUTTON" @click="listed = 1">Show them</button>
    </SettingsCategory>
    <template #actions>
      <button type="button" data-test="free-cancel" :class="CANCEL_BUTTON" @click="emit('close')">Cancel</button>
      <button type="submit" data-test="free-set" :disabled="!ready || busy" :class="PRIMARY_BUTTON">{{ over && data === 'stays' ? 'Save' : 'Set date' }}</button>
    </template>
  </SettingsPanel>

  <ModalShell :show="!!asking" wide :danger="asking?.harsh" :title="asking?.title" @close="close">
    <div data-test="free-asking" class="space-y-3 text-sm/6 text-quiet text-pretty">
      <p v-for="p in asking.says" :key="p">{{ p }}</p>
      <p v-if="failed" role="alert" :class="ERROR">{{ failed }}</p>
    </div>
    <template #footer>
      <button type="button" :class="CANCEL_BUTTON" @click="close">Cancel</button>
      <button type="button" data-test="free-confirm" :disabled="busy" :class="asking.harsh ? DANGER_BUTTON : PRIMARY_BUTTON" @click="save">{{ asking.confirm }}</button>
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
import { CANCEL_BUTTON, COMPACT_SECONDARY_BUTTON, DANGER_BUTTON, ERROR, fieldClass, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToField } from '../../../agentrq/frontend/src/utils/forms'
import { deleteFree, endFree, fetchFree, findFree, keepFree } from '../adminApi'
import { plural } from '../money'
import FreeList from './FreeList.vue'

const props = defineProps({ plan: { type: Object, required: true } })
const emit = defineEmits(['close', 'signedOut'])

const WEEK = 7 * 24 * 60 * 60 * 1000
const NOBODY = 'Nothing was changed: nobody there has the plan any more, or it'
const SEEN_AFTER = 3000
const MAIL = {
  true: 'Every admin gets an email at once, and again 7 days and 1 day before.',
  false: 'This server sends no email, so nobody is told by one: the date is only on their Billing page.',
}
const { addToast } = useToasts()
const { read, waiting } = useServerWait()

const free = ref(null)
const error = ref('')
// 'all', 'one', or 'date' for those that have the dates of moved.
const who = ref('all')
const moved = ref(null)
const email = ref('')
// The organizations of that address, null until it was looked for.
const found = ref(null)
const chosen = ref('')
const at = ref('')
// Whether the data of whoever has no plan 'stays' or is 'deleted', and when.
const data = ref('stays')
const goneAt = ref('')
const problems = ref({})
// What a dialog asks: { title, says, confirm, harsh, does, done }: does asks the
// server, and done is the toast for how many it changed.
const asking = ref(null)
// Counts the times that the list is read, 0 while it is not shown.
const listed = ref(0)
const failed = ref('')
const busy = ref(false)
const panel = ref(null)

const everybody = computed(() => (free.value.organizations === 1 ? 'the only organization' : `all ${free.value.organizations.toLocaleString('en-US')} organizations`))
const whom = computed(() => [
  { value: 'all', label: `All (${free.value.organizations.toLocaleString('en-US')})` }, { value: 'one', label: 'One organization' },
  ...(moved.value ? [{ value: 'date', label: moved.value.endsAt ? `Those on ${day(moved.value.endsAt)}` : `Those after ${props.plan.name}` }] : []),
])
// Whether it is about those whose plan has ended: they have but the other date.
const over = computed(() => who.value === 'date' && !moved.value.endsAt)
const deletable = computed(() => free.value.mail && free.value.selling)
const cannot = computed(() => (free.value.mail ? 'It stays: no plan is on sale, so nobody could keep it by choosing one.' : 'It stays: this server sends no email, and nothing is deleted that nobody was told of.'))
// One that is near may stay where only the other date changes.
const soonest = computed(() => local(Math.min(Date.now() + WEEK, who.value === 'date' ? new Date(moved.value.endsAt) : Infinity)))
const least = computed(() => Math.min(Date.now() + 2 * WEEK, who.value === 'date' && moved.value.deletesAt ? new Date(moved.value.deletesAt) : Infinity))
const earliest = computed(() => [local(least.value), over.value ? '' : at.value].sort().at(-1))
const ready = computed(() => (over.value || at.value) && (data.value === 'stays' || goneAt.value))
// How many lose their data as it is set now.
const going = computed(() => [...free.value.endings, ...free.value.ended].reduce((n, e) => n + (e.deletesAt ? e.organizations : 0), 0))
const goingSays = computed(() => {
  const kept = free.value.kept ? ` ${plural(free.value.kept, 'organization keeps', 'organizations keep')} ${props.plan.name} for good.` : ''
  return `${going.value ? `${plural(going.value, 'organization loses', 'organizations lose')} their data, unless they choose a plan before.` : 'No data is going to be deleted.'}${kept}`
})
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
    const answer = await read(() => fetchFree(props.plan.name))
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
  goToField(at.email ? 'free-email' : at.deletesAt ? 'free-gone' : 'free-at')
}

const canEnd = (o) => o.status === 'free' && !o.kept
// One whose subscription ended since has no plan, and can get this one again.
const isExempt = (o) => o.status === 'free' && o.kept
const NO_PLAN = { freeEnded: 'its plan has ended', ended: 'its subscription ended', none: 'no plan' }
const stands = (o) => NO_PLAN[o.status] ?? (o.kept ? 'for good' : o.endsAt ? `ends on ${when(o.endsAt)}${o.deletesAt ? `, data deleted from ${when(o.deletesAt)} on` : ''}` : 'no date')
const dataSays = (e) => (e.deletesAt ? `Data deleted from ${when(e.deletesAt)} on` : 'Data stays')
const manySay = (e) => `${plural(e.organizations, 'organization')}${free.value.mail && e.untold ? `, ${e.untold === e.organizations ? '' : `${e.untold.toLocaleString('en-US')} of them `}not told by email yet` : ''}`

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
    if (!answer.organizations.length) return refuse({ email: 'They are an admin of no organization that has this plan or could get it.' })
    found.value = answer.organizations
    chosen.value = answer.organizations.find(canEnd)?.id ?? ''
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
  at.value = ending.endsAt ? local(ending.endsAt) : ''
  data.value = ending.deletesAt || !ending.endsAt && deletable.value ? 'deleted' : 'stays'
  goneAt.value = ending.deletesAt ? local(ending.deletesAt) : ''
  problems.value = {}
  nextTick(() => goToField(ending.endsAt ? 'free-at' : 'free-data'))
}

/** What stands in a field of dates as the server takes it. */
const iso = (typed) => new Date(typed).toISOString()
/** What a dialog says of a date for the data. */
const goneSays = (deletesAt, n) => `Whoever has no plan by ${when(deletesAt)} loses their data from then on, with everything in it: ${n} as of now. Nobody can bring it back.`

function ask() {
  const deletesAt = data.value === 'deleted' ? iso(goneAt.value) : undefined
  if (over.value) return askData(deletesAt)
  const endsAt = iso(at.value), dates = { endsAt, deletesAt }
  if (who.value === 'all') return askEnd(dates, everybody.value, plural(free.value.organizations, 'organization'))
  if (who.value === 'date') return askEnd({ ...dates, was: moved.value.endsAt, wasDeletes: moved.value.deletesAt }, ...Array(2).fill(plural(moved.value.organizations, 'organization')))
  if (!chosen.value) return refuse({ email: found.value ? 'Choose one that has the plan and is not exempt.' : 'Find the organization first.' })
  const { name, endsAt: was, deletesAt: wasDeletes } = found.value.find((o) => o.id === chosen.value)
  return askEnd({ ...dates, organizationId: chosen.value, was, wasDeletes }, name, 'this one')
}

function askEnd(which, name, many) {
  const { endsAt, deletesAt } = which
  asking.value = {
    title: `End ${props.plan.name} for ${name}?`, confirm: 'Set date', harsh: !!deletesAt,
    says: [
      `The plan ends on ${when(endsAt)}. After that there is no plan until somebody subscribes.${deletesAt ? '' : ' Nothing is deleted while there is none.'}`,
      deletesAt && goneSays(deletesAt, many),
      replaced.value && `${plural(replaced.value, 'organization has', 'organizations have')} a date already, which this one replaces.`,
      free.value.mail ? `Every admin gets an email now. Where the first one cannot be sent, the plan ends later: 7 days after one was.${deletesAt ? ' The data goes no earlier than 14 days after an email that names the date.' : ''}` : 'This server sends no email, so nobody is told by one. The Billing page shows the date.',
    ].filter(Boolean),
    does: () => endFree(which),
    done: (n) => (n ? [`${props.plan.name} ends on ${day(endsAt)} for ${plural(n, 'organization')}.`, 'success'] : [`${NOBODY} ends then already.`, 'info']),
  }
}

function askData(deletesAt) {
  const many = plural(moved.value.organizations, 'organization'), was = moved.value.deletesAt
  asking.value = {
    title: deletesAt ? `Delete the data of ${many}?` : `Keep the data of ${many}?`, confirm: deletesAt ? 'Set date' : 'Keep it', harsh: !!deletesAt,
    says: deletesAt ? [goneSays(deletesAt, many), 'Every admin gets an email now. The data goes no earlier than 14 days after it.'] : ['It stays for as long as they have no plan. Every admin who was told of a date gets an email.'],
    does: () => deleteFree({ deletesAt, was }),
    done: (n) => (n ? [deletesAt ? `The data of ${plural(n, 'organization')} is deleted from ${day(deletesAt)} on.` : `The data of ${plural(n, 'organization')} stays.`, 'success'] : ['Nothing was changed: it is so already, or they have another date by now.', 'info']),
  }
}

function takeBack(which, name) {
  asking.value = {
    title: `Keep ${props.plan.name} for ${name}?`, confirm: 'Take date back',
    says: [`The plan goes on without an end. Their data stays.${free.value.mail ? ' Every admin who was told of the date gets an email.' : ''}`],
    does: () => endFree(which),
    done: (n) => (n ? [`${props.plan.name} goes on for ${plural(n, 'organization')}.`, 'success'] : [`${NOBODY} goes on already.`, 'info']),
  }
}

function exempt(o) {
  const { name } = props.plan, keep = !isExempt(o)
  asking.value = {
    title: keep ? `Keep ${name} for ${o.name} for good?` : `Exempt ${o.name} no more?`, confirm: keep ? 'Keep it for good' : 'Exempt no more',
    says: [keep ? `${o.status === 'free' ? '' : `It gets ${name} and can work again. `}It costs nothing and has the limits of ${name}. No date reaches it, and its data is never deleted for want of a plan.` : `It stays on ${name}, and the next date that you set for all is for it too.`],
    does: () => keepFree(o.id, keep),
    done: (n) => (n ? [keep ? `${o.name} keeps ${name} for good.` : `${o.name} is exempt no more.`, 'success'] : ['Nothing was changed: it is so already, or it has another plan by now.', 'info']),
  }
}

async function close() {
  asking.value = null
  failed.value = ''
  await nextTick()
  panel.value?.$el.focus({ preventScroll: true })
}

async function save() {
  const { does, done } = asking.value
  busy.value = true
  failed.value = ''
  try {
    const answer = await does()
    if (!answer) return emit('signedOut')
    free.value = answer
    addToast(...done(answer.changed))
    lookAgain()
    if (listed.value) listed.value++
    who.value = 'all'
    moved.value = null
    data.value = 'stays'
    at.value = goneAt.value = email.value = ''
    forget()
    await close()
  } catch (e) {
    if (e.field) {
      await close()
      return refuse({ [e.field]: e.message })
    }
    failed.value = e.message
  } finally {
    busy.value = false
  }
}

// The emails go after the answer: who was told by then is shown a moment later.
let again
function lookAgain() {
  clearTimeout(again)
  if (free.value.mail && [...free.value.endings, ...free.value.ended].some((e) => e.untold)) {
    again = setTimeout(async () => { free.value = (await fetchFree(props.plan.name).catch(() => null)) ?? free.value }, SEEN_AFTER)
  }
}
onBeforeUnmount(() => clearTimeout(again))
</script>
