// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The add-on's calls, through the app's apiCall, so it renews the session and
// backs off as the app's own calls do, and a refusal has its status and reason.
import { API_BASE_URL, apiCall, apiFetch, callError } from '../../agentrq/frontend/src/api'

const enc = encodeURIComponent
const invitation = (id) => `/organization/invitations/${enc(id)}`
const member = (userId) => `/organization/members/${enc(userId)}`

/** The organization of the account worked on, with its people. */
export async function fetchOrganization() {
  return (await apiCall('/organization', 'Failed to load your organization')).organization
}

/** A new organization called `name`, or with none their own, for a person in none. `{ organization, accountId }`. */
export function createOrganization(name) {
  return post('/organization', 'Failed to create your organization', name && { name })
}

/** For its admins. */
export function renameOrganization(name) {
  return apiCall('/organization', 'Failed to rename your organization', { method: 'PUT', body: { name } })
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

/** Leaving: removing oneself, which is every member's to do. */
export function leaveOrganization() {
  return apiCall('/organization/membership', 'Failed to leave', { method: 'DELETE' })
}

export function removeMember(userId) {
  return apiCall(member(userId), 'Failed to remove them', { method: 'DELETE' })
}

/** `{ accounts, canCreate }`: the accounts the person can work on, and whether they may make an organization. */
export function fetchWorkplaces() {
  return apiCall('/organizations', 'Failed to load your organizations')
}

/** The accounts alone: `[{ accountId, name, role, founder }]`, `founder` where the organization is their own. */
export async function fetchAccounts() {
  return (await fetchWorkplaces()).accounts
}

/** The person's own organization with all it holds, for good. `name` is what they typed, which the server checks too. */
export function deleteOrganization(name) {
  return apiCall('/organization', 'Failed to delete the organization', { method: 'DELETE', body: { name } })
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

// A POST the server takes only from the app's own pages says so with
// X-Requested-With, which CORS lets no other site send: over plain HTTP behind
// a proxy that changes the Host, the server cannot tell otherwise and refuses it.
async function post(path, fallback, body) {
  const headers = { 'X-Requested-With': 'fetch', ...(body && { 'Content-Type': 'application/json' }) }
  const res = await apiFetch(`${API_BASE_URL}${path}`, { method: 'POST', headers, ...(body && { body: JSON.stringify(body) }) })
  if (!res.ok) throw await callError(res, fallback)
  return res.status === 204 ? null : res.json()
}

/** Moves a workspace of the account worked on to another account of the person's. */
export function moveWorkspace(workspaceId, accountId) {
  return post(`/organization/workspaces/${enc(workspaceId)}/move`, 'Failed to move the workspace', { accountId })
}

/** What moving everything to that account would leave, and why it cannot: `{ name, refusals, staying: [{ title, names }], merges: [{ workspaceId, otherId, name, forkOfId?, allowsAll, says }], apart: [{ name, why, otherName? }] }`. */
export function previewMove(accountId) {
  return apiCall(`/organization/move/${enc(accountId)}`, 'Failed to look up what would move')
}

/** Begins to move everything there. `name` is the organization's, which the server checks too, and `merges` what the preview said: with others nothing moves. */
export function moveEverything(accountId, name, merges) {
  return post('/organization/move', 'Failed to move everything', { accountId, name, merges })
}

/** How far the last move from the account worked on is: `{ state, accountId?, why? }`. */
export function fetchMove() {
  return apiCall('/organization/move', 'Failed to look up the move')
}

// Answering one's own invitation.
const answer = (path, fallback) => post(`/organization-invitations${path}`, fallback)

/** `{ accountId }`, the account now joined. */
export function acceptInvitation(id) {
  return answer(`/${enc(id)}/accept`, 'Failed to join')
}

export function declineInvitation(id) {
  return answer(`/${enc(id)}/decline`, 'Failed to decline')
}

/** Leaves them open, and a sign-in asks about them no more. */
export function askLater() {
  return answer('/later', 'Failed to put it off')
}

/** The ways to sign in here. */
export function fetchSignInConfig() {
  return apiCall('/auth/config', 'Failed to load the ways to sign in')
}
