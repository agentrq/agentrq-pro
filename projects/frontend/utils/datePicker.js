// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Safari on a Mac leaves its calendar open once a day is picked: it closes
// only when the date field loses focus. Other browsers close theirs, and
// change the field while their month arrows are used, so they are left alone.
// So are phones, whose pickers change it while their wheels turn.
export const calendarStaysOpen = () => navigator.vendor === 'Apple Computer, Inc.'
  && !window.matchMedia?.('(pointer: coarse)').matches;

function leaveAndReturn(field) {
  field.blur();
  field.focus({ preventScroll: true });
}

// `v-closes-on-pick` on a date field leaves it and comes back once a day is
// picked in Safari's calendar; a function as the value says what to do instead.
export const vClosesOnPick = {
  mounted(field, { value = leaveAndReturn }) {
    // A day typed, or walked to with the arrow keys, is not yet picked.
    let keyed = false;
    const unkeyed = () => { keyed = false; };
    field.addEventListener('keydown', () => { keyed = true; });
    field.addEventListener('pointerdown', unkeyed);
    field.addEventListener('focus', unkeyed);
    field.addEventListener('change', () => {
      // A typed day also "changes" as the field is left: it is not called back.
      if (!keyed && document.activeElement === field && calendarStaysOpen()) value(field);
    });
  },
};
