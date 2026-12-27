<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The admins' Limits page: how many of each thing an organization may have.
     Every limit the server knows is on it, under its category. Built from
     the shared parts of a settings page. -->
<template>
  <AdminLayout fill>
    <div class="flex flex-col w-full flex-1 min-h-0">
      <div class="w-full px-4 py-2 mb-6 shrink-0 flex flex-row items-start justify-between gap-4">
        <div class="flex flex-col min-w-0 flex-1">
          <h1 class="text-lg md:text-2xl font-black text-gray-800 dark:text-zinc-200 truncate leading-tight">Limits</h1>
          <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">
            How much an organization may have. Everyone has an organization of their own.
          </p>
        </div>
      </div>

      <div class="px-4 flex flex-col gap-4 flex-1 min-h-0">
        <div v-if="error" data-test="limits-error" role="alert"
          class="p-3 rounded-sm bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-xs text-red-700 dark:text-red-300 break-words">
          {{ error }}
        </div>

        <LoadingState v-if="loading" class="py-8" :label="waiting ? SERVER_AWAY : undefined" />
        <div v-else-if="!rows">
          <button ref="retry" type="button" data-test="limits-retry" :class="SECONDARY_BUTTON" @click="reload">Try again</button>
        </div>

        <SettingsPanel v-else ref="panel" tabindex="-1" data-test="limits-panel" title="System defaults"
          :help="help" @submit="save()">
          <template v-if="plans.length" #intro>
            <p data-test="limits-plans" class="text-sm/6 text-quiet text-pretty">What a plan has of its own is set on the <RouterLink to="/admin/stripe" class="text-ink font-medium underline underline-offset-2 rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25">Plans page</RouterLink>.</p>
          </template>
          <SettingsCategory v-for="c in categories" :key="c.title" data-test="limit-category" :title="c.title" :help="c.help">
            <!-- For the eye: each cell has its plan's name for a screen reader. -->
            <div v-if="plans.length" aria-hidden="true" data-test="plan-names" class="hidden @min-[64rem]/settings:grid gap-x-10 grid-cols-[minmax(0,18rem)_minmax(0,1fr)] text-xs/5 text-quiet">
              <span />
              <div class="grid gap-x-8 grid-cols-[14rem_minmax(0,1fr)]">
                <span>System default</span>
                <div class="grid gap-x-4 grid-cols-[repeat(var(--plans),minmax(0,9rem))]" :style="{ '--plans': plans.length }">
                  <span v-for="p in plans" :key="p.id" class="truncate" :title="p.name">{{ p.name }}</span>
                </div>
              </div>
            </div>
            <SettingRow v-for="row in c.rows" :id="`limit-${row.key}`" :key="row.key" data-test="limit-row" :label="row.label" :help="row.help" :error="row.error">
              <template #default="f">
                <div :class="plans.length ? 'grid gap-x-8 gap-y-3 items-center @min-[64rem]/settings:grid-cols-[14rem_minmax(0,1fr)]' : ''">
                  <NumberField :id="f.id" v-model="row.value" :data-test="f.id" :unit="row.unit" placeholder="Unlimited" :disabled="busy" :invalid="f.invalid"
                    :described-by="note(row) ? `${f.describedBy} ${f.id}-from` : f.describedBy" @input="edited(row)" @change="check(row)" />
                  <PlanCells v-if="plans.length" :plans="plans" :limit="row" />
                </div>
                <p v-if="note(row)" :id="`${f.id}-from`" :data-test="`${f.id}-from`" class="mt-1.5 text-xs/5 text-quiet">{{ note(row) }}</p>
              </template>
              <template #after>
                <!-- Pressed, it leaves the focus in its field: an error shown there would move it from under the click. -->
                <button v-if="row.stale" type="button" :data-test="`limit-${row.key}-reload`" :disabled="busy" :aria-describedby="`limit-${row.key}-error`"
                  :class="SECONDARY_BUTTON" class="mt-2" @mousedown.prevent @click="refresh(row.key)">Reload</button>
              </template>
            </SettingRow>
          </SettingsCategory>
          <template #actions>
            <p v-if="failed" data-test="limits-failed" role="alert" :class="[ERROR, ACTIONS_MESSAGE]">{{ failed }}</p>
            <WrongFields :fields="wrongFields" />
            <button type="button" data-test="limits-cancel" :disabled="busy || (!changes.length && !unsure)" :class="CANCEL_BUTTON" @click="cancel">Cancel</button>
            <button type="submit" data-test="limits-save" :disabled="busy || counting || !changes.length" :class="PRIMARY_BUTTON">{{ counting ? 'Counting…' : 'Save' }}</button>
          </template>
        </SettingsPanel>

        <!-- A 0 typed for an empty field would lock everybody out. -->
        <DeleteModal :show="!!none.length" title="Allow none?" confirm-label="Allow none" @close="keepLimits" @confirm="save(true)">
          <template #icon><svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M18.364 5.636A9 9 0 105.636 18.364 9 9 0 0018.364 5.636zm0 0L5.636 18.364" /></svg></template>
          <p ref="question" tabindex="-1" data-test="limits-none" class="outline-none">
            With 0, every new one is refused, for every organization{{ plans.length ? ' whose plan has no number of its own' : '' }}: <span class="text-black dark:text-white font-semibold">{{ none.map((r) => r.label).join(', ') }}</span>. For no limit, leave the field empty.
          </p>
        </DeleteModal>

        <DeleteModal :show="!!losing" title="Delete old finished tasks?" :confirm-label="losing?.plansAway ? 'Save' : 'Save and delete'" @close="keepTasks" @confirm="save(true, true)">
          <div ref="question" tabindex="-1" data-test="limits-deletes" class="outline-none">
            <p v-if="losing.plansAway">{{ AWAY }} Once it is on again, every finished task that nobody touched for {{ losing.days === 1 ? 'a day' : `${losing.days} days` }} is deleted, with its messages and files.</p>
            <p v-else>
              From {{ when(losing.from) }} on, every finished task that nobody touched for {{ losing.days === 1 ? 'a day' : `${losing.days} days` }} is deleted, with its messages and files.
              <template v-if="losing.tasks || losing.all">That is <span class="text-black dark:text-white font-semibold">{{ howMany(losing) }}</span> now.</template>
              <template v-else>There are too many tasks to count how many that is now.</template>
            </p>
            <p v-if="plans.length">This is for organizations without a plan, and those whose plan says Default.</p>
            <p class="mt-3">Change it until then, and nothing is lost. A deleted task cannot be brought back.</p>
          </div>
        </DeleteModal>
      </div>
    </div>
  </AdminLayout>
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import AdminLayout from '../../../agentrq/frontend/src/components/AdminLayout.vue'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import SettingRow from '../../../agentrq/frontend/src/components/SettingRow.vue'
import SettingsCategory from '../../../agentrq/frontend/src/components/SettingsCategory.vue'
import SettingsPanel from '../../../agentrq/frontend/src/components/SettingsPanel.vue'
import WrongFields from '../../../agentrq/frontend/src/components/WrongFields.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { withClock } from '../../../agentrq/frontend/src/composables/useTimeFormat'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { ACTIONS_MESSAGE } from '../../../agentrq/frontend/src/utils/adminRegions'
import { CANCEL_BUTTON, ERROR, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchDefaults, previewDefault, saveDefaults } from '../api'
import PlanCells from '../components/PlanCells.vue'

const UNLIMITED = 'unlimited'
const MOST = 1000000
const DAY = 24 * 60 * 60 * 1000
const wrong = (r) => `Type a whole number from ${r.least} to ${MOST} in digits only, or leave it empty for no limit.`
// For a save the server did not answer, or answered with a failure of its own.
const UNCONFIRMED = 'The server could not confirm the save.'

// The plans are the Stripe add-on's.
const AWAY = 'Nothing is deleted while the Stripe add-on is off, as only it knows which plan an organization has.'

const router = useRouter()
const { addToast, notifyError } = useToasts()
// A row for each limit, its field empty while there is none; null until they
// are read. `stored` is each field as the server has it.
const rows = ref(null)
const stored = ref({})
// The plans organizations can have, with their own limits; none without an
// add-on that has plans.
const plans = ref([])
// Whether the add-on that knows them is off, though organizations have some.
const away = ref(false)
const error = ref('')
const loading = ref(true)
const busy = ref(false)
const panel = ref(null)
// The limits about to be saved as 0, while the page asks whether that is meant.
const none = ref([])
// What a shorter time to keep things would delete, while the page asks.
const losing = ref(null)
const question = ref(null)
// Whether that is being counted. An edit ends a count: the answer to one that
// is no longer the last is ignored.
const counting = ref(false)
let count = 0
// Why the last save as a whole failed.
const failed = ref('')
// `stored` may be old: a save may have reached the database though it failed,
// or another admin changed a limit.
const unsure = ref(false)
const retry = ref(null)

const { read, waiting } = useServerWait()
// This page's own: one opened since it was left has a field of the same id.
const field = (key) => panel.value?.$el.querySelector(`#limit-${key}`)
const when = (at) => new Date(at).toLocaleString('en-US', withClock({ month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }))
// About: one that others sit under is counted, and goes, only after those.
const howMany = ({ tasks, all }) => `${!all ? 'more than ' : tasks ? 'about ' : ''}${tasks.toLocaleString('en-US')} ${tasks === 1 && all ? 'task' : 'tasks'}`
const signedOut = () => router.replace('/admin/login')

const help = computed(() => `These hold for every organization${plans.value.length ? ' without a plan, and wherever a plan says Default' : ''}, from the moment you save. An empty field is no limit.`)

function show({ defaults, kinds, plans: all = [], plansAway = false }) {
  const set = new Map(defaults.map((d) => [d.kind, d.value === UNLIMITED ? '' : d.value]))
  const from = new Map(defaults.map((d) => [d.kind, d.deletesFrom]))
  rows.value = kinds.map((k) => ({ ...k, value: set.get(k.key) ?? '', from: from.get(k.key), error: '', stale: false }))
  stored.value = Object.fromEntries(rows.value.map((r) => [r.key, r.value]))
  plans.value = all
  away.value = plansAway
  unsure.value = false
  failed.value = ''
}

/** What a limit that deletes does not do yet, '' for nothing. */
function note(row) {
  if (away.value && row.deletes && stored.value[row.key]) return AWAY
  return row.from ? `Deletes from ${when(row.from)} on. Change it until then, and nothing is lost.` : ''
}

/** The rows under their categories, both in the server's order. */
const categories = computed(() => {
  const out = new Map()
  for (const r of rows.value) {
    if (!out.has(r.category.title)) out.set(r.category.title, { ...r.category, rows: [] })
    out.get(r.category.title).rows.push(r)
  }
  return [...out.values()]
})

// What the bar links to: every field that says what is wrong with it.
const wrongFields = computed(() => rows.value.filter((r) => r.error).map((r) => ({ id: `limit-${r.key}`, label: r.label })))

const changes = computed(() => rows.value.filter((r) => r.value.trim() !== stored.value[r.key]))

async function load() {
  loading.value = true
  error.value = ''
  try {
    const answer = await read(() => fetchDefaults())
    if (!answer) return signedOut()
    show(answer)
  } catch (err) {
    error.value = err.message
  } finally {
    loading.value = false
  }
}

/** What had the focus is disabled or gone: it stays in the panel, or on Try again. */
async function keepFocus() {
  await nextTick()
  ;(panel.value?.$el ?? retry.value)?.focus({ preventScroll: true })
}

async function reload() {
  await load()
  keepFocus()
}

/** What was asked is no longer so: an answer on its way is not waited for. */
function stopCounting() {
  count++
  counting.value = false
}

function edited(row) {
  Object.assign(row, { error: '', stale: false })
  stopCounting()
}

/** Says at the row's field what is wrong with its number, and whether anything is. */
function check(row) {
  const value = row.value.trim()
  const bad = !/^\d*$/.test(value) || (value && Number(value) < row.least) || Number(value) > MOST
  if (bad) row.error = wrong(row)
  return bad
}

async function cancel() {
  stopCounting()
  // What may have been saved is read again, or not shown at all.
  if (unsure.value) {
    rows.value = null
    return reload()
  }
  failed.value = ''
  for (const r of rows.value) Object.assign(r, { value: stored.value[r.key], error: '' })
  keepFocus()
}

/** The row's field takes the focus, the whole row in view; `away` is said
 *  once the page is left. */
async function focusField(key, away) {
  await nextTick()
  const input = field(key)
  if (input) {
    input.focus()
    // Its Reload too, which the Save bar covers on a phone.
    input.closest('[data-test="limit-row"]').scrollIntoView({ block: 'nearest' })
  } else if (away) notifyError(away)
}

/**
 * Reads what another admin changed. What is typed in a field that was not
 * refused stays, over the value it was typed over: had that changed too, the
 * next save says so.
 */
async function refresh(key) {
  stopCounting()
  busy.value = true
  let answer
  try {
    answer = await fetchDefaults()
  } catch {
    busy.value = false
    rows.value.find((r) => r.key === key).error = 'Reloading failed. Try again.'
    return focusField(key)
  }
  busy.value = false
  if (!answer) return signedOut()
  const typed = rows.value.filter((r) => !r.stale && r.value.trim() !== stored.value[r.key])
  const over = stored.value
  show(answer)
  for (const { key: kept, value } of typed) {
    unsure.value ||= stored.value[kept] !== over[kept]
    stored.value[kept] = over[kept]
    rows.value.find((r) => r.key === kept).value = value
  }
  focusField(key)
}

function keepLimits() {
  field(none.value[0].key).focus()
  none.value = []
}

function keepTasks() {
  field(losing.value.key).focus()
  losing.value = null
}

/** Saves what changed, all of it or nothing; meant is that a 0 is, and counted
 *  that the admin knows what a shorter time deletes. */
async function save(meant = false, counted = false) {
  const saving = changes.value
  // Said of the last try, not of this one.
  failed.value = ''
  const bad = saving.filter(check)
  if (bad.length) return focusField(bad[0].key, `${bad[0].label}: ${bad[0].error}`) // gone if Allow none outlived the page
  none.value = meant ? [] : saving.filter((r) => /^0+$/.test(r.value.trim()))
  if (none.value.length) {
    await nextTick()
    return question.value.focus()
  }
  losing.value = null
  const deleting = counted ? null : saving.find((r) => r.deletes && r.value.trim())
  if (deleting) return ask(deleting)
  busy.value = true
  for (const r of rows.value) Object.assign(r, { error: '', stale: false })
  try {
    const answer = await saveDefaults(saving.map((r) => ({ kind: r.key, value: r.value.trim() || UNLIMITED, was: stored.value[r.key] || UNLIMITED })))
    if (!answer) return signedOut()
    show(answer)
    keepFocus()
    addToast('Limits saved. They count from now on.', 'success')
  } catch (err) {
    busy.value = false // the fields take the focus again
    if (err.conflict) return refuseStale(saving.filter((r) => err.kinds.includes(r.key)), err.message)
    let away = `Limits: ${err.message}`
    if (err.status < 500) failed.value = err.message
    else {
      unsure.value = true
      failed.value = `${UNCONFIRMED} Save again, or press Cancel to see what is stored.`
      away = `Limits: ${UNCONFIRMED} Open Limits to see what is stored.`
    }
    await focusField(saving[0].key, away)
  } finally {
    busy.value = false
  }
}

/** Counts what the row's number would delete, and asks whether to save it.
 *  Nothing is locked meanwhile. Whether it is shorter is the server's to say:
 *  another admin may have changed it since this page was read. */
async function ask(row) {
  const mine = ++count
  const days = Number(row.value)
  row.error = ''
  counting.value = true
  let answer, uncounted
  try {
    answer = await previewDefault(row.key, days)
  } catch (err) {
    uncounted = err
  }
  if (mine !== count) return
  counting.value = false
  if (uncounted) {
    row.error = 'Nothing was saved: what this deletes could not be counted. Try again.'
    return focusField(row.key)
  }
  if (!answer) return signedOut()
  if (!answer.shorter) return save(true, true)
  losing.value = { ...answer, key: row.key, days, from: Date.now() + DAY }
  await nextTick()
  question.value.focus()
}

/** Another admin changed these since the page read them: nothing was saved. */
function refuseStale(stale, message) {
  unsure.value = true
  for (const r of stale) Object.assign(r, { error: message, stale: true })
  return focusField(stale[0].key, `${stale.map((r) => r.label).join(', ')}: ${message}`)
}

onMounted(load)
onBeforeUnmount(stopCounting)
</script>
