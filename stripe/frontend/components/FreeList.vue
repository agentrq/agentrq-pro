<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Every organization that has Free or had it, and what becomes of its data:
     those first whose data is deleted first. -->
<template>
  <div data-test="free-list">
    <ul>
      <li v-for="o in rows" :key="o.id" data-test="free-row" class="py-3 border-b border-line grid items-center gap-x-6 gap-y-0.5 sm:grid-cols-[minmax(0,1fr)_11rem_13rem]">
        <span class="min-w-0">
          <span class="block text-sm/6 font-semibold text-ink break-words">{{ o.name }}</span>
          <span class="block text-xs/5 text-quiet break-words">{{ o.who }}</span>
        </span>
        <span class="min-w-0 text-xs/5 text-quiet tabular-nums break-words">{{ o.plan }}</span>
        <span class="text-xs/5 text-ink tabular-nums sm:text-right">{{ o.data }}</span>
      </li>
    </ul>
    <p v-if="error" role="alert" data-test="free-list-error" class="mt-3" :class="ERROR">{{ error }}</p>
    <div v-if="busy || error || !all && rows.length < count" class="mt-3 flex items-center gap-4">
      <button type="button" data-test="free-list-more" :disabled="busy" :class="SECONDARY_BUTTON" @click="more">{{ busy ? 'Loading…' : error ? 'Try again' : 'Show more' }}</button>
      <span v-if="count" class="text-xs/5 text-quiet tabular-nums">{{ rows.length.toLocaleString('en-US') }} of {{ plural(count, 'organization') }}</span>
    </div>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { ERROR, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchFreeOrganizations } from '../adminApi'
import { plural } from '../money'
import { freeSays } from '../plans'

// name is what the plan is called.
const props = defineProps({ name: { type: String, required: true } })
const emit = defineEmits(['signed-out'])
const organizations = ref([])
const count = ref(0)
// Whether asking for more brought none, however many the server counts.
const all = ref(false)
const busy = ref(false)
const error = ref('')
const rows = computed(() => organizations.value.map((o) => ({ ...o, ...freeSays(o, props.name) })))

const PAGE = 100

// Reads the list anew, with more of it.
async function more() {
  const had = organizations.value.length
  busy.value = true
  error.value = ''
  try {
    const page = await fetchFreeOrganizations(had + PAGE)
    if (!page) return emit('signed-out')
    organizations.value = page.organizations
    count.value = page.count
    all.value = page.organizations.length <= had
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
more()
</script>
