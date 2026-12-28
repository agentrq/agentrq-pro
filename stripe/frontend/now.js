// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { onMounted, onUnmounted, ref } from 'vue'

/** The time, for a day that is reckoned from it: a page left open overnight has the new one within a minute, or as soon as it is looked at. */
export function useNow() {
  const now = ref(Date.now())
  const look = () => { now.value = Date.now() }
  let timer
  onMounted(() => {
    timer = setInterval(look, 60000)
    document.addEventListener('visibilitychange', look)
  })
  onUnmounted(() => {
    clearInterval(timer)
    document.removeEventListener('visibilitychange', look)
  })
  return now
}
