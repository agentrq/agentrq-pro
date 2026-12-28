// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Signing out on a page that has no app around it: as the app's own sign-out
// does, so nothing of theirs stays in this browser.
import { nextTick, ref, useTemplateRef } from 'vue'
import { API_BASE_URL } from '../../agentrq/frontend/src/api'
import { countUnsent, forgetPerson } from '../../agentrq/frontend/src/composables/useForgetPerson'
import { usePushNotifications } from '../../agentrq/frontend/src/composables/usePushNotifications'

/** Ends the session and forgets `user` here; false when the server did not end it. */
export async function endSession(user, { accountGone = false } = {}) {
  const res = await fetch(`${API_BASE_URL}/auth/logout`, { method: 'POST', headers: { 'X-Requested-With': 'fetch' } }).catch(() => null)
  // An account that is gone has no session to keep.
  if (!res?.ok && !accountGone) return false
  await forgetPerson({ signedOut: true, userId: user.cacheKey ?? user.id })
  return true
}

/**
 * Sign-out by a button: `askSignOut` asks first, in the dialog of the
 * template's ref `modal`, when messages not sent yet would be deleted.
 */
export function useSignOut({ user, busy, problem }) {
  const { unsubscribe } = usePushNotifications()
  const unsent = ref(0)
  const modal = useTemplateRef('modal')

  async function signOut() {
    unsent.value = 0
    busy.value = true
    problem.value = ''
    // Before the session goes: taking it off the server needs it.
    await unsubscribe()
    if (await endSession(user.value)) return window.location.reload()
    problem.value = 'You are still signed in. Try again.'
    busy.value = false
  }

  async function askSignOut() {
    unsent.value = countUnsent()
    if (!unsent.value) return signOut()
    await nextTick()
    modal.value.focus()
  }

  return { unsent, askSignOut, signOut }
}
