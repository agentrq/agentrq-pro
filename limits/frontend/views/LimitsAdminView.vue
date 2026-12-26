<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The admins' Limits page: how many of each thing an organization may have.
     Laid out as a block of the config page, with its Cancel and Save. -->
<template>
  <AdminLayout>
    <div class="flex flex-col w-full">
      <div class="w-full px-4 py-2 mb-6 shrink-0 flex flex-row items-start justify-between gap-4">
        <div class="flex flex-col min-w-0 flex-1">
          <h1 class="text-lg md:text-2xl font-black text-gray-800 dark:text-zinc-200 truncate leading-tight">Limits</h1>
          <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">
            How much an organization may have. Everyone has an organization of their own.
          </p>
        </div>
        <!-- There from the start, or the page jumps as it loads. -->
        <AddLimitMenu :kinds="left" :disabled="busy || !rows" @add="add" />
      </div>

      <div class="px-4 flex flex-col gap-4 pb-10">
        <div v-if="error" data-test="limits-error" role="alert"
          class="p-3 rounded-sm bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-xs text-red-700 dark:text-red-300 break-words">
          {{ error }}
        </div>

        <LoadingState v-if="loading" class="py-8" :label="waiting ? SERVER_AWAY : undefined" />
        <div v-else-if="!rows">
          <button type="button" data-test="limits-retry" :class="SECONDARY_BUTTON" @click="load">Try again</button>
        </div>

        <form v-else ref="panel" tabindex="-1" novalidate aria-labelledby="limits-defaults" data-test="limits-panel" @submit.prevent="save"
          class="bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm outline-none">
          <div class="p-4 sm:p-8 flex flex-col gap-6">
            <header class="pb-6 border-b border-gray-100 dark:border-zinc-800">
              <h2 id="limits-defaults" class="text-base/7 font-semibold text-gray-900 dark:text-white">System defaults</h2>
              <p class="mt-2 text-sm/6 text-gray-500 dark:text-zinc-400">
                These hold for every organization, from the moment you save. Lowering a limit stops and removes nothing: only new ones are refused.
              </p>
            </header>

            <div v-if="!rows.length" data-test="limits-empty" class="py-10 px-4 text-center border border-dashed border-gray-200 dark:border-zinc-800 rounded-sm">
              <p class="text-[10px] font-black uppercase tracking-widest text-gray-400 dark:text-zinc-500">No limits</p>
              <p class="text-xs text-gray-500 dark:text-zinc-400 mt-2">An organization may have as much as it wants. Add a limit to change that.</p>
            </div>
            <!-- A container, so a row stacks wherever it is narrow. -->
            <div v-else class="@container">
              <div class="divide-y divide-gray-100 dark:divide-zinc-800">
                <div v-for="row in rows" :key="row.key" data-test="limit-row"
                  class="grid gap-x-8 gap-y-3 py-5 first:pt-0 last:pb-0 @xl:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
                  <div class="min-w-0">
                    <label :for="`limit-${row.key}`" class="block text-sm/6 font-semibold text-gray-900 dark:text-white">{{ row.label }}</label>
                    <p :id="`limit-${row.key}-help`" class="mt-1 text-xs/5 text-gray-500 dark:text-zinc-400">{{ row.help }}</p>
                  </div>
                  <div class="min-w-0 self-start">
                    <div class="flex items-center gap-2">
                      <input :id="`limit-${row.key}`" v-model="row.value" :data-test="`limit-${row.key}`" type="text" inputmode="numeric" autocomplete="off" placeholder="Unlimited"
                        :disabled="busy" :aria-invalid="!!row.error" :aria-describedby="`limit-${row.key}-help${row.error ? ` limit-${row.key}-error` : ''}`" @input="row.error = ''"
                        class="block min-w-0 flex-1 pointer-coarse:min-h-11 rounded-md bg-white dark:bg-white/5 px-3 py-1.5 font-mono text-base/6 sm:text-sm/6 text-gray-900 dark:text-white outline-1 -outline-offset-1 placeholder:font-sans placeholder:text-gray-400 dark:placeholder:text-zinc-500 focus:outline-2 focus:-outline-offset-2 disabled:opacity-50"
                        :class="row.error ? 'outline-red-500 dark:outline-red-500/70 focus:outline-red-600 dark:focus:outline-red-400' : 'outline-gray-300 dark:outline-white/10 focus:outline-gray-900 dark:focus:outline-white'" />
                      <button type="button" data-test="limit-remove" :aria-label="`Remove ${row.label}`" :disabled="busy" :class="['shrink-0 pointer-coarse:min-h-11', CHAT_DANGER_BUTTON]" @click="remove(row)">Remove</button>
                    </div>
                    <FieldError v-if="row.error" :id="`limit-${row.key}-error`" role="alert" :message="row.error" />
                  </div>
                </div>
              </div>
            </div>

            <StickyActions>
              <button type="button" data-test="limits-cancel" :disabled="busy || !changed" :class="CANCEL_BUTTON" @click="cancel">Cancel</button>
              <button type="submit" data-test="limits-save" :disabled="busy || !changed" :class="PRIMARY_BUTTON">Save</button>
            </StickyActions>
          </div>
        </form>
      </div>
    </div>
  </AdminLayout>
</template>

<script setup>
import { computed, nextTick, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import AdminLayout from '../../../agentrq/frontend/src/components/AdminLayout.vue'
import FieldError from '../../../agentrq/frontend/src/components/FieldError.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import StickyActions from '../../../agentrq/frontend/src/components/StickyActions.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { CANCEL_BUTTON, CHAT_DANGER_BUTTON, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import AddLimitMenu from '../components/AddLimitMenu.vue'
import { deleteDefault, fetchDefaults, saveDefault } from '../api'

const UNLIMITED = 'unlimited'
const MOST = 1000000
const WRONG = `Type a whole number from 0 to ${MOST}, or leave it empty for no limit.`

const router = useRouter()
const { addToast } = useToasts()
// The limits as the server has them, and the form's rows, an empty value
// being unlimited; null until they are read.
const stored = ref(null)
const rows = ref(null)
const error = ref('')
const loading = ref(true)
const busy = ref(false)
const panel = ref(null)

const { read, waiting } = useServerWait()
const field = (key) => document.getElementById(`limit-${key}`)
const signedOut = () => router.replace('/admin/login')

/** The rows of an answer, in the order the kinds have. */
function rowsOf({ defaults, kinds }) {
  return kinds.flatMap((k) => {
    const d = defaults.find((x) => x.kind === k.key)
    return d ? [{ ...k, value: d.value === UNLIMITED ? '' : d.value, error: '' }] : []
  })
}

function show(answer) {
  stored.value = answer
  rows.value = rowsOf(answer)
  error.value = ''
}

const left = computed(() => (stored.value?.kinds ?? []).filter((k) => !rows.value.some((r) => r.key === k.key)))

/** What Save would do: each row that is new or changed, and each one gone. */
const changes = computed(() => {
  const before = new Map(rowsOf(stored.value).map((r) => [r.key, r.value]))
  const now = new Set(rows.value.map((r) => r.key))
  return {
    save: rows.value.filter((r) => before.get(r.key) !== r.value.trim()),
    remove: [...before.keys()].filter((key) => !now.has(key)),
  }
})
const changed = computed(() => changes.value.save.length + changes.value.remove.length > 0)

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

async function add(kind) {
  const order = stored.value.kinds.map((k) => k.key)
  rows.value = [...rows.value, { ...kind, value: '', error: '' }].sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key))
  await nextTick()
  field(kind.key).focus()
}

async function remove(row) {
  const at = rows.value.indexOf(row)
  rows.value = rows.value.filter((r) => r !== row)
  await nextTick()
  // The next field, or the last, never the top of the page.
  const next = rows.value[Math.min(at, rows.value.length - 1)]
  if (next) field(next.key).focus()
  else keepFocus()
}

/** Cancel and Save are disabled once done: the focus stays in the panel. */
async function keepFocus() {
  await nextTick()
  panel.value.focus({ preventScroll: true })
}

function cancel() {
  show(stored.value)
  keepFocus()
}

/** Marks the row, whose field takes the focus. */
async function refuse(row, message) {
  row.error = message
  await nextTick()
  field(row.key).focus()
}

/** Takes only the kind just saved from the answer: another admin's change in
 *  it would look like one to undo, if a later limit is refused. */
function saved(kind, answer) {
  const of = (list, is) => list.filter((d) => (d.kind === kind) === is)
  stored.value = { ...stored.value, defaults: [...of(stored.value.defaults, false), ...of(answer.defaults, true)] }
}

async function save() {
  const { save: saving, remove: removing } = changes.value
  const wrong = saving.find((r) => !/^\d*$/.test(r.value.trim()) || Number(r.value) > MOST)
  if (wrong) return refuse(wrong, WRONG)
  busy.value = true
  error.value = ''
  let row, answer
  try {
    for (const key of removing) {
      answer = await deleteDefault(key)
      if (!answer) return signedOut()
      saved(key, answer)
    }
    for (row of saving) {
      answer = await saveDefault(row.key, row.value.trim() || UNLIMITED)
      if (!answer) return signedOut()
      saved(row.key, answer)
    }
    show(answer)
    keepFocus()
    addToast('Limits saved. They count from now on.', 'success')
  } catch (err) {
    // What was saved before it is no longer a change; the rest still is.
    busy.value = false
    if (row) await refuse(row, err.message)
    else error.value = err.message
  } finally {
    busy.value = false
  }
}

onMounted(load)
</script>
