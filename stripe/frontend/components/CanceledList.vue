<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The organizations whose subscription ended, and when their data is deleted. -->
<template>
  <LoadingState v-if="loading" class="py-8" :label="waiting ? SERVER_AWAY : undefined" />
  <div v-else-if="!answer" data-test="canceled-failed" role="alert">
    <p :class="ERROR">{{ error }}</p>
    <button type="button" data-test="canceled-retry" :class="['mt-3', SECONDARY_BUTTON]" @click="load">Try again</button>
  </div>
  <!-- The page itself does not scroll. -->
  <div v-else data-test="canceled-list" class="flex-1 min-h-0 overflow-y-auto -mx-1 px-1 pb-1 space-y-4">
    <p v-if="!answer.count" data-test="canceled-none" class="text-sm/6 text-quiet">No subscription has ended.</p>
    <p v-else-if="!answer.deletes" data-test="canceled-off" class="text-xs/5 text-quiet text-pretty">Nothing is deleted: this version only says when it would be. Their admins are told that the data is still there.</p>
    <p v-else data-test="canceled-on" class="text-xs/5 text-quiet text-pretty">Their data is deleted for good, 14 days after an email told their admins, or later: at most 10 a day. Whoever subscribes before keeps it.</p>
    <section v-if="answer.count" class="bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm px-4 sm:px-8 py-3">
      <ul>
        <li v-for="o in rows" :key="o.id" data-test="canceled-row" class="py-3 grid items-center gap-x-6 gap-y-0.5 sm:grid-cols-[minmax(0,1fr)_9rem_16rem]">
          <span class="min-w-0">
            <span class="block text-sm/6 font-semibold text-ink break-words">{{ o.name }}</span>
            <span class="block text-xs/5 text-quiet break-words">{{ o.who }}</span>
          </span>
          <span class="text-xs/5 text-quiet tabular-nums">{{ o.ended }}</span>
          <span class="text-xs/5 text-ink tabular-nums sm:text-right">{{ o.data }}</span>
          <!-- Counted only when asked for: it can take seconds for each. -->
          <span v-if="o.dated" class="sm:col-span-3 min-h-11 sm:min-h-6 flex items-center text-xs/5">
            <span v-if="counted[o.id]?.says" role="status" data-test="canceled-contents" class="tabular-nums text-pretty" :class="counted[o.id].failed ? 'text-red-700 dark:text-red-300' : 'text-ink'">{{ counted[o.id].says }}</span>
            <button v-if="!counted[o.id]?.says || counted[o.id].failed" type="button" data-test="canceled-count" class="py-3 sm:py-0 font-semibold underline text-ink disabled:opacity-50" :class="counted[o.id]?.says && 'ml-2'" :aria-label="`Count what is in ${o.name} of ${o.who}`" :disabled="counted[o.id]?.busy" @click="count(o.id)">{{ counted[o.id]?.busy ? 'Counting…' : counted[o.id] ? 'Try again' : 'Count what is in it' }}</button>
          </span>
        </li>
      </ul>
    </section>
    <p v-if="answer.count > rows.length" data-test="canceled-more" class="text-xs/5 text-quiet">And {{ plural(answer.count - rows.length, 'more organization') }}.</p>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { ERROR, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchCanceled, fetchContents } from '../adminApi'
import { plural } from '../money'
import { canceledSays, contentsSay } from '../plans'

const emit = defineEmits(['signed-out'])
const { read, waiting } = useServerWait()
// { organizations, count, deletes }, null until they are read.
const answer = ref(null)
const loading = ref(true)
const error = ref('')
const rows = computed(() => answer.value.organizations.map((o) => ({ ...o, ...canceledSays(o, answer.value.deletes) })))

async function load() {
  loading.value = true
  try {
    answer.value = await read(fetchCanceled)
    if (!answer.value) emit('signed-out')
  } catch (e) {
    error.value = e.message
  } finally {
    loading.value = false
  }
}

// { busy, says, failed } of each that was counted, by its id.
const counted = ref({})
async function count(id) {
  counted.value[id] = { busy: true }
  try {
    const contents = await fetchContents(id)
    if (!contents) return emit('signed-out')
    counted.value[id] = { says: contentsSay(contents) }
  } catch (e) {
    counted.value[id] = { says: e.message, failed: true }
  }
}

onMounted(load)
</script>
