// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Sentences other add-ons give for this one's screens, under a key of their
 * objects: `keptAtDeletion`, as the server's account settings reads it, and
 * `newOrganizationNote`, what somebody should know before creating one.
 */
import { ref } from 'vue'
import { onAddOns } from '../../agentrq/frontend/src/addOnRegistry'

/** What the add-ons that are on say under `key`, as one paragraph; '' until read. */
export function useAddOnSentences(key) {
  const said = ref('')
  onAddOns().then((on) => { said.value = on.flatMap((a) => a[key] ?? []).join(' ') })
  return said
}
