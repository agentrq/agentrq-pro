// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// A member of an organization who is no admin has no Billing: no tab in the
// settings and no page. The server refuses them all the same; this is so that
// there is nothing to open.
import { fetchUser } from '../../agentrq/frontend/src/api'
import { closedAccount } from '../../agentrq/frontend/src/utils/closedAccount'
import { useToasts } from '../../agentrq/frontend/src/composables/useToasts'
import { fetchAccounts, fetchOrganization } from '../../authn/frontend/api'

const BILLING_TAB = 'addon-stripe-billing'

// Whether the account worked on is a member's, as last read. Switching loads
// the app anew, and a role that changes is read at the next of these pages.
let member = false

// Whether an organization is their own, whose subscription ends with it and
// with their account.
let founder = false

export const isMember = () => member
export const isFounder = () => founder

/** Forgets what was read, as for the next person. */
export function forgetMember() {
  member = false
  founder = false
}

/** The router guard: where a member is sent instead of Billing, else nothing. */
export async function memberLanding(to) {
  if (!['/settings', '/billing', '/no-plan'].includes(to.path)) return
  let accounts, me
  try {
    [accounts, me] = await Promise.all([fetchAccounts(), fetchUser()])
  } catch {
    // The server refuses a member whatever the page shows. What is lost with a
    // subscription is better said to one who has none than not at all.
    founder = true
    return
  }
  founder = accounts.some((a) => a.founder)
  const current = me.accountId || me.id
  member = accounts.find((a) => a.accountId === current)?.role === 'member'
  const billing = to.path === '/billing' || to.query.tab === BILLING_TAB
  if (!member) {
    if (to.path === '/no-plan') return '/billing'
    return
  }
  if (to.path === '/no-plan') return closedAccount.value ? undefined : '/'
  if (!billing) return
  // An email goes to admins and names its organization, in the address: one
  // other than this.
  const meant = to.query.organization
  if (meant) {
    const here = await fetchOrganization().catch(() => null)
    if (here && here.id !== meant) {
      useToasts().addToast('Your email was about another organization. Switch to it in your profile menu to see its Billing.', 'info')
    }
  }
  return closedAccount.value ? '/no-plan' : { path: '/settings', query: { tab: 'addon-authn-organization' } }
}
