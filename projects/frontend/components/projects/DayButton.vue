<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- A calendar day (a start, target or due date) shown as text and edited
     in place. A day, never a moment: the value is "YYYY-MM-DD", or "" for
     none, and it is picked with the browser's date picker, as DateTimeInput
     picks its date, which draws no clock. Enter or a click opens the picker;
     Delete or Backspace clears the day. `pastWarning` turns a day before
     today red, for a target or a due date. The hidden field holds the focus
     while the picker is open: Safari's closes only when the field loses it. -->
<template>
  <span class="relative inline-flex" data-test="day-button">
    <button ref="button" type="button" :aria-label="ariaLabel" :title="title" :aria-disabled="disabled ? 'true' : null"
            class="h-7 px-1.5 -mx-0.5 rounded-md text-xs tabular-nums outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25 transition-colors"
            :class="[tone, disabled ? 'cursor-default' : 'hover:bg-gray-100 dark:hover:bg-zinc-800', inField && byKeyboard && 'ring-2 ring-gray-900/20 dark:ring-white/25']"
            @click="pick" @keydown="onKeydown">
      <span class="[text-box:trim-both_cap_alphabetic]" data-test="day-text">{{ day ? formatDay(day) : placeholder }}</span>
    </button>
    <input ref="input" v-closes-on-pick="leave" type="date" :value="day" :min="min || undefined" :max="max || undefined" tabindex="-1" :disabled="disabled"
           :aria-label="label" :aria-hidden="inField ? undefined : 'true'"
           class="absolute inset-0 opacity-0 pointer-events-none w-full" data-test="day-input" @change="set($event.target.value)"
           @focus="inField = true" @blur="inField = false" @keydown="onFieldKeydown" />
  </span>
</template>

<script setup>
import { computed, ref } from 'vue';
import { vClosesOnPick } from '../../utils/datePicker';
import { formatDay, isDay, isPast, longDay, today } from '../../utils/projects';

const props = defineProps({
  modelValue: { type: String, default: '' },
  // What the day is ("Target date"), for its label and tooltip.
  label: { type: String, default: 'Date' },
  placeholder: { type: String, default: 'Set date' },
  min: { type: String, default: '' },
  max: { type: String, default: '' },
  disabled: Boolean,
  pastWarning: Boolean,
});
const emit = defineEmits(['update:modelValue']);
const button = ref(null);
const input = ref(null);
const inField = ref(false);
// Whether the picker was opened from the keyboard, which then gets the button back.
const byKeyboard = ref(false);

// Only a real day is shown; anything else reads as none.
const day = computed(() => (isDay(props.modelValue) ? props.modelValue : ''));
const past = computed(() => props.pastWarning && isPast(day.value));
const tone = computed(() => {
  if (past.value) return 'text-red-600 dark:text-red-400';
  return day.value ? 'text-gray-700 dark:text-zinc-300' : 'text-gray-400 dark:text-zinc-500';
});
const title = computed(() => {
  if (!day.value) return props.label;
  const isToday = day.value === today();
  return `${props.label}: ${isToday ? 'today, ' : ''}${longDay(day.value)}`;
});
const ariaLabel = computed(() => (day.value ? title.value : `${props.label}: none`));

function set(value) {
  if (value !== day.value) emit('update:modelValue', value);
}
function pick(e) {
  if (props.disabled) return;
  // A click made with the keyboard counts no presses.
  byKeyboard.value = e.detail === 0;
  input.value.focus({ preventScroll: true });
  try {
    input.value.showPicker();
  } catch {
    // No showPicker (an older browser), or it refused: the field itself takes the keys.
  }
}
function leave() {
  input.value.blur();
  if (byKeyboard.value) button.value.focus({ preventScroll: true });
}
// Enter, Escape and Tab in the unseen field go back to the button; Tab then moves on from it.
function onFieldKeydown(e) {
  if (!['Enter', 'Escape', 'Tab'].includes(e.key)) return;
  if (e.key !== 'Tab') {
    e.preventDefault();
    e.stopPropagation();
  }
  button.value.focus({ preventScroll: true });
}
function onKeydown(e) {
  if (props.disabled || (e.key !== 'Delete' && e.key !== 'Backspace') || !day.value) return;
  e.preventDefault();
  set('');
}
</script>
