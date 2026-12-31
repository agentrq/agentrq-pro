// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * Sentences other add-ons give for this one's screens, under a key of their
 * objects: `keptAtDeletion`, as the server's account settings reads it, and
 * `newOrganizationNote`, what somebody should know before creating one. And the
 * component one of them draws in the place of this one's: `deletionDialog`, as
 * the account settings read it too.
 */
import { computed } from 'vue'
import { addOnsOn } from '../../agentrq/frontend/src/addOnRegistry'

/**
 * What the add-ons on for `user` say under `key`, as one paragraph. From the
 * page's own read of them: one of its own would stay empty after a failure the
 * page recovers from.
 */
export function useAddOnSentences(key, user) {
  return computed(() => addOnsOn(user.value).flatMap((a) => a[key] ?? []).join(' '))
}

/** The first component that an add-on on for `user` has under `key`, or fallback. */
export function useAddOnPart(key, user, fallback) {
  return computed(() => addOnsOn(user.value).find((a) => a[key])?.[key] ?? fallback)
}
