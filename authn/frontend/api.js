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

/** What an invitation's link shows signed out, its address half hidden. */
export async function previewInvitation(token) {
  return (await apiCall('/auth/invitation', 'Failed to load the invitation', { method: 'POST', body: { token } })).invitation
}

/** The yes of who is about to sign in by the link. */
export function agreeToInvitation(token) {
  return apiCall('/auth/invitation/yes', 'Failed to accept the invitation', { method: 'POST', body: { token } })
}

/** For who is signed in: `{ invitation, emailMatches }`. */
export function openInvitation(token) {
  return apiCall('/organization-invitations/open', 'Failed to load the invitation', { method: 'POST', body: { token } })
}

/** The open invitations to the person's own address. */
export async function fetchMyInvitations() {
  return (await apiCall('/organization-invitations', 'Failed to load your invitations')).invitations
}

/** `{ accountId }`, the account now joined. */
export function acceptInvitation(id) {
  return apiCall(`/organization-invitations/${enc(id)}/accept`, 'Failed to join', { method: 'POST' })
}

export function declineInvitation(id) {
  return apiCall(`/organization-invitations/${enc(id)}/decline`, 'Failed to decline', { method: 'POST' })
}

/** Leaves them open, and a sign-in asks about them no more. */
export function askLater() {
  return apiCall('/organization-invitations/later', 'Failed to put it off', { method: 'POST' })
}

/** The ways to sign in here. */
export function fetchSignInConfig() {
  return apiCall('/auth/config', 'Failed to load the ways to sign in')
}
