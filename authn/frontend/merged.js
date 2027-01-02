// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The names of the workspaces that the move of everything merges, kept in this
// tab until they are told on the page it ends on: the server keeps no list of a
// move that is over. They are told to the account they went to alone.

export const MERGED_KEY = 'agentrq:authn:merged'

// A browser that refuses storage tells nothing.
function attempt(run) {
  try {
    return run()
  } catch {
    return null
  }
}

/** Keeps what moving to the account merges, in place of what was kept before. */
export const keepMerged = (accountId, names) => attempt(() => sessionStorage.setItem(MERGED_KEY, JSON.stringify({ accountId, names })))

/** Forgets it: nothing was moved. */
export const forgetMerged = () => attempt(() => sessionStorage.removeItem(MERGED_KEY))

/** What was merged into the account, once: [] for nothing, or for another account. */
export function takeMerged(accountId) {
  const kept = attempt(() => JSON.parse(sessionStorage.getItem(MERGED_KEY)))
  forgetMerged()
  return kept?.accountId === accountId ? kept.names : []
}
