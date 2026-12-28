// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The add-on's calls, through the app's apiCall, so it renews the session and
// backs off as the app's own calls do, and a refusal has its status and reason.
import { apiCall } from '../../agentrq/frontend/src/api'

const enc = encodeURIComponent
const invitation = (id) => `/organization/invitations/${enc(id)}`
const member = (userId) => `/organization/members/${enc(userId)}`

/** The organization of the account worked on, with its people. */
export async function fetchOrganization() {
  return (await apiCall('/organization', 'Failed to load your organization')).organization
}

/** For its admins: `{ invitations: [{ id, email, role, expiresAt, … }] }`. */
export function fetchInvitations() {
  return apiCall('/organization/invitations', 'Failed to load the invitations')
}

/** `{ invitation, link? }`; `link` only when the server sent no email. */
export function inviteMember(email, role) {
  return apiCall('/organization/invitations', 'Failed to invite them', { method: 'POST', body: { email, role } })
}

/** A new link for an open invitation, mailed again: as inviteMember answers. */
export function sendInvitationAgain(id) {
  return apiCall(`${invitation(id)}/send`, 'Failed to send the invitation', { method: 'POST' })
}

export function takeBackInvitation(id) {
  return apiCall(invitation(id), 'Failed to take the invitation back', { method: 'DELETE' })
}

export function setMemberRole(userId, role) {
  return apiCall(member(userId), 'Failed to change the role', { method: 'PUT', body: { role } })
}

/** By oneself, that is leaving. */
export function removeMember(userId) {
  return apiCall(member(userId), 'Failed to remove them', { method: 'DELETE' })
}

/** The accounts the person can work on: `[{ accountId, name, role }]`. */
export async function fetchAccounts() {
  return (await apiCall('/organizations', 'Failed to load your organizations')).accounts
}
