<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The page's Add button, over a menu of the limits that are not on the page
     yet. The menu is drawn as the app's own dropdown (ItemPicker) and floats
     inside the window. ↓ or Enter opens it, ↑ ↓ Home End move, Escape closes. -->
<template>
  <div class="shrink-0" @keydown="onKeydown">
    <span ref="trigger" class="inline-flex">
      <PageActionButton ref="button" data-test="limit-add" aria-haspopup="menu" :aria-expanded="open" :disabled="disabled || !kinds.length"
        :title="kinds.length ? undefined : 'Every limit is on the page'" @click="open ? close() : show()">
        Add limit
      </PageActionButton>
    </span>
    <div v-if="open" ref="menu" role="menu" aria-label="Add limit" data-test="limit-menu"
      class="fixed top-0 left-0 z-[130] flex flex-col w-52 max-w-[calc(100vw-1rem)] overflow-y-auto custom-scrollbar bg-white dark:bg-zinc-900 border border-gray-200/80 dark:border-zinc-700/70 rounded-xl shadow-[0_12px_32px_-8px_rgba(0,0,0,0.18)] dark:shadow-[0_12px_32px_-8px_rgba(0,0,0,0.6)] p-1">
      <button v-for="k in kinds" :key="k.key" type="button" role="menuitem" tabindex="-1" data-test="limit-option" @click="pick(k)" @mousemove="$event.currentTarget.focus()"
        class="shrink-0 px-2 py-1.5 pointer-coarse:min-h-11 rounded-md text-left text-xs font-medium text-gray-800 dark:text-zinc-100 outline-none focus:bg-gray-100 dark:focus:bg-zinc-800">{{ k.label }}</button>
    </div>
  </div>
</template>

<script setup>
import { nextTick, onBeforeUnmount, ref } from 'vue'
import PageActionButton from '../../../agentrq/frontend/src/components/PageActionButton.vue'
import { useAnchoredMenu } from '../../../agentrq/frontend/src/composables/useAnchoredMenu'
import { stepIndex } from '../../../agentrq/frontend/src/composables/usePicker'

const props = defineProps({
  // Those to offer, [{ key, label }].
  kinds: { type: Array, required: true },
  disabled: Boolean,
})
const emit = defineEmits(['add'])

const trigger = ref(null)
const button = ref(null)
const menu = ref(null)
const open = ref(false)
useAnchoredMenu({ open, trigger, menu, away: () => close(false), align: () => 'right' })

const items = () => [...menu.value.children]
const focus = (i) => items()[i].focus({ preventScroll: false })

function onOutside(e) {
  if (!menu.value.contains(e.target) && !trigger.value.contains(e.target)) close(false)
}

async function show() {
  open.value = true
  document.addEventListener('mousedown', onOutside)
  await nextTick()
  focus(0)
}

function close(refocus = true) {
  open.value = false
  document.removeEventListener('mousedown', onOutside)
  if (refocus) button.value.$el.focus()
}
onBeforeUnmount(() => document.removeEventListener('mousedown', onOutside))

function pick(kind) {
  close(false) // the new limit's field takes the focus
  emit('add', kind)
}

function onKeydown(e) {
  if (!open.value) {
    if (e.key === 'ArrowDown' && props.kinds.length) {
      e.preventDefault()
      show()
    }
    return
  }
  const n = props.kinds.length
  const at = items().indexOf(document.activeElement)
  const to = { ArrowDown: () => stepIndex(at, 1, n), ArrowUp: () => stepIndex(at, -1, n), Home: () => 0, End: () => n - 1 }[e.key]
  if (to) {
    e.preventDefault()
    focus(to())
  } else if (e.key === 'Escape') {
    e.stopPropagation()
    close()
  } else if (e.key === 'Tab') {
    close(false)
  }
}
</script>
