// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Safari on a Mac leaves its calendar open once a day is picked: it closes
// only when the date field loses focus. `v-closes-on-pick` on such a field
// leaves it and comes back; a function as the value says what to do instead.

function leaveAndReturn(field) {
  field.blur();
  field.focus({ preventScroll: true });
}

export const vClosesOnPick = {
  mounted(field, { value = leaveAndReturn }) {
    // A day typed into the field "changes" it too, with the key still down,
    // and a phone's picker changes it while its wheels turn: neither is a pick.
    let typing = false;
    const stop = () => { typing = false; };
    field.addEventListener('keydown', () => { typing = true; });
    field.addEventListener('keyup', stop);
    field.addEventListener('blur', stop);
    field.addEventListener('change', () => {
      if (!typing && !window.matchMedia?.('(pointer: coarse)').matches) value(field);
    });
  },
};
