// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// A person's account in an organization they joined has no supervisor
// workspace: the server makes one only at sign-up. So it is asked for once
// they are there and it holds no workspace, as the server's own part does for
// whoever signed up. One that was just moved there, which the page's address
// names, does not count.
import { ensureSupervisorWorkspace, fetchUser, fetchWorkspaces } from '../../agentrq/frontend/src/api'
import { useWorkspaceStore } from '../../agentrq/frontend/src/stores/workspaceStore'
import { forgetMerged } from './merged'

let asked = ''

export const supervisorPart = {
  async signedIn() {
    try {
      const me = await fetchUser()
      if (!me?.accountId || me.accountId === me.id || me.accountId === asked) return
      asked = me.accountId
      // Archived ones too: a supervisor put away is not made again.
      const moved = new URLSearchParams(globalThis.location.search).get('moved')
      if ((await fetchWorkspaces(true)).workspaces?.some((w) => !moved || w.id !== moved && w.forkOfId !== moved)) return
      await ensureSupervisorWorkspace()
      await useWorkspaceStore().fetchWorkspaces()
    } catch (err) {
      console.error('Failed to set up the supervisor workspace:', err)
    }
  },
  forgetPerson() {
    asked = ''
    forgetMerged()
  },
}
