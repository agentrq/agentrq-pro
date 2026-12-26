<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The admins' Limits page: how many of each thing an organization may have.
     Every limit the server knows is on it, under its category. Laid out as a
     block of the config page, with its sections, Cancel and Save. -->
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

        <form v-else ref="panel" tabindex="-1" novalidate aria-labelledby="limits-defaults" data-test="limits-panel" @submit.prevent="save()"
          class="min-h-0 overflow-y-auto scroll-pb-32 bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm outline-none">
          <!-- The panel scrolls; its Cancel and Save stay at its bottom, and never cover the field in focus. -->
          <div class="p-4 sm:p-8 flex flex-col gap-6">
            <header class="pb-6 border-b border-gray-100 dark:border-zinc-800">
              <h2 id="limits-defaults" class="text-base/7 font-semibold text-gray-900 dark:text-white">System defaults</h2>
              <p class="mt-2 text-sm/6 text-gray-500 dark:text-zinc-400">
                These hold for every organization, from the moment you save. An empty field is no limit.
              </p>
            </header>

            <div class="divide-y divide-gray-100 dark:divide-zinc-800">
              <fieldset v-for="c in categories" :key="c.title" data-test="limit-category" class="min-w-0 py-6 first:pt-0 last:pb-0">
                <legend class="float-left w-full text-sm/6 font-semibold text-gray-900 dark:text-white">{{ c.title }}</legend>
                <p class="clear-both text-xs/5 text-gray-500 dark:text-zinc-400">{{ c.help }}</p>
                <div class="clear-both mt-4 rounded-lg border border-gray-200 dark:border-zinc-800 bg-gray-50/50 dark:bg-white/[0.02] px-4 py-5 sm:px-6">
                  <!-- A container, so a row stacks wherever it is narrow. -->
                  <div class="@container">
                    <div class="divide-y divide-gray-100 dark:divide-zinc-800">
                      <div v-for="row in c.rows" :key="row.key" data-test="limit-row"
                        class="grid gap-x-8 gap-y-3 py-5 first:pt-0 last:pb-0 @xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
                        <div class="min-w-0">
                          <label :for="`limit-${row.key}`" class="block text-sm/6 font-semibold text-gray-900 dark:text-white">{{ row.label }}</label>
                          <p :id="`limit-${row.key}-help`" class="mt-1 text-xs/5 text-gray-500 dark:text-zinc-400">{{ row.help }}</p>
                        </div>
                        <div class="min-w-0 self-start">
                          <input :id="`limit-${row.key}`" v-model="row.value" :data-test="`limit-${row.key}`" type="text" inputmode="numeric" autocomplete="off" placeholder="Unlimited"
                            :disabled="busy" :aria-invalid="!!row.error" :aria-describedby="`limit-${row.key}-help${row.error ? ` limit-${row.key}-error` : ''}`" @input="edited(row)"
                            class="block w-full pointer-coarse:min-h-11 rounded-md bg-white dark:bg-white/5 px-3 py-1.5 font-mono text-base/6 sm:text-sm/6 text-gray-900 dark:text-white outline-1 -outline-offset-1 placeholder:font-sans placeholder:text-gray-400 dark:placeholder:text-zinc-500 focus:outline-2 focus:-outline-offset-2 disabled:opacity-50"
                            :class="row.error ? 'outline-red-500 dark:outline-red-500/70 focus:outline-red-600 dark:focus:outline-red-400' : 'outline-gray-300 dark:outline-white/10 focus:outline-gray-900 dark:focus:outline-white'" />
                          <p v-if="row.from" :data-test="`limit-${row.key}-from`" class="mt-2 text-xs/5 text-gray-500 dark:text-zinc-400">Deletes from {{ when(row.from) }} on. Change it until then, and nothing is lost.</p>
                          <FieldError v-if="row.error" :id="`limit-${row.key}-error`" role="alert" :message="row.error" />
                          <button v-if="row.stale" type="button" :data-test="`limit-${row.key}-reload`" :disabled="busy" :aria-describedby="`limit-${row.key}-error`"
                            :class="SECONDARY_BUTTON" class="mt-2" @click="refresh(row.key)">Reload</button>
                        </div>
                      </div>
                    </div>
                  </div>
                </div>
              </fieldset>
            </div>

            <StickyActions>
              <p v-if="failed" data-test="limits-failed" role="alert" :class="[ERROR, ACTIONS_MESSAGE]">{{ failed }}</p>
              <button type="button" data-test="limits-cancel" :disabled="busy || (!changes.length && !unsure)" :class="CANCEL_BUTTON" @click="cancel">Cancel</button>
              <button type="submit" data-test="limits-save" :disabled="busy || counting || !changes.length" :class="PRIMARY_BUTTON">{{ counting ? 'Counting…' : 'Save' }}</button>
            </StickyActions>
          </div>
        </form>

        <!-- A 0 typed for an empty field would lock everybody out. -->
        <DeleteModal :show="!!none.length" title="Allow none?" confirm-label="Allow none" @close="keepLimits" @confirm="save(true)">
          <template #icon><svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M18.364 5.636A9 9 0 105.636 18.364 9 9 0 0018.364 5.636zm0 0L5.636 18.364" /></svg></template>
          <p ref="question" tabindex="-1" data-test="limits-none" class="outline-none">
            With 0, every new one is refused, for every organization: <span class="text-black dark:text-white font-semibold">{{ none.map((r) => r.label).join(', ') }}</span>. For no limit, leave the field empty.
          </p>
        </DeleteModal>

        <DeleteModal :show="!!losing" title="Delete old finished tasks?" confirm-label="Save and delete" @close="keepTasks" @confirm="save(true, true)">
          <div ref="question" tabindex="-1" data-test="limits-deletes" class="outline-none">
            <p>
              From {{ when(losing.from) }} on, every finished task that nobody touched for {{ losing.days === 1 ? 'a day' : `${losing.days} days` }} is deleted, with its messages and files.
              <template v-if="losing.tasks || losing.all">That is <span class="text-black dark:text-white font-semibold">{{ howMany(losing) }}</span> now.</template>
              <template v-else>There are too many tasks to count how many that is now.</template>
            </p>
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
import FieldError from '../../../agentrq/frontend/src/components/FieldError.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import StickyActions from '../../../agentrq/frontend/src/components/StickyActions.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { withClock } from '../../../agentrq/frontend/src/composables/useTimeFormat'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { ACTIONS_MESSAGE } from '../../../agentrq/frontend/src/utils/adminRegions'
import { CANCEL_BUTTON, ERROR, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchDefaults, previewDefault, saveDefaults } from '../api'

const UNLIMITED = 'unlimited'
const MOST = 1000000
const DAY = 24 * 60 * 60 * 1000
const wrong = (r) => `Type a whole number from ${r.least} to ${MOST} in digits only, or leave it empty for no limit.`
// For a save the server did not answer, or answered with a failure of its own.
const UNCONFIRMED = 'The server could not confirm the save.'

const router = useRouter()
const { addToast, notifyError } = useToasts()
// A row for each limit, its field empty while there is none; null until they
// are read. `stored` is each field as the server has it.
const rows = ref(null)
const stored = ref({})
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
const field = (key) => panel.value?.querySelector(`#limit-${key}`)
const when = (at) => new Date(at).toLocaleString('en-US', withClock({ month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }))
// About: one that others sit under is counted, and goes, only after those.
const howMany = ({ tasks, all }) => `${!all ? 'more than ' : tasks ? 'about ' : ''}${tasks.toLocaleString('en-US')} ${tasks === 1 && all ? 'task' : 'tasks'}`
const signedOut = () => router.replace('/admin/login')

function show({ defaults, kinds }) {
  const set = new Map(defaults.map((d) => [d.kind, d.value === UNLIMITED ? '' : d.value]))
  const from = new Map(defaults.map((d) => [d.kind, d.deletesFrom]))
  rows.value = kinds.map((k) => ({ ...k, value: set.get(k.key) ?? '', from: from.get(k.key), error: '', stale: false }))
  stored.value = Object.fromEntries(rows.value.map((r) => [r.key, r.value]))
  unsure.value = false
  failed.value = ''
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
  ;(panel.value ?? retry.value)?.focus({ preventScroll: true })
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
  const bad = saving.find((r) => !/^\d*$/.test(r.value.trim()) || (r.value.trim() && Number(r.value) < r.least) || Number(r.value) > MOST)
  if (bad) {
    bad.error = wrong(bad)
    return focusField(bad.key, `${bad.label}: ${bad.error}`) // gone if Allow none outlived the page
  }
  none.value = meant ? [] : saving.filter((r) => /^0+$/.test(r.value.trim()))
  if (none.value.length) {
    await nextTick()
    return question.value.focus()
  }
  losing.value = null
  const deleting = counted ? null : saving.find((r) => r.deletes && r.value.trim())
  failed.value = ''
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
