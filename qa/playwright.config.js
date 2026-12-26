// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The add-ons' end-to-end checks: AgentRQ's own Playwright rig (its servers,
// ports, users and fixtures), running each add-on's <name>/qa/*.spec.js
// against the server built from this module, with every add-on the checks
// walk turned on. It imports no Playwright of its own: AgentRQ's qa folder has
// the one copy its fixtures use, and a second would refuse to load.
import { createPrivateKey, sign } from 'node:crypto'
import { existsSync, readFileSync } from 'node:fs'
import { join, resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')

// The server with the add-ons in, built from this module (README): AgentRQ's
// rig would build its own, which has none. Set before AgentRQ's config is
// read, which hands it to the backend it starts.
const server = join(root, 'agentrq-server')
if (!process.env.QA_BACKEND_CMD) {
  if (!existsSync(server)) {
    throw new Error('qa: build the server first: go build -tags agentrq_qa -o agentrq-server github.com/agentrq/agentrq/backend/cmd/server')
  }
  process.env.QA_BACKEND_CMD = server
}
const { default: agentrq } = await import('../agentrq/qa/playwright.config.js')

// qaLicense is a license key for the run's server, signed with the QA key
// (license-qa.key), whose private half is published: only a server built with
// -tags agentrq_qa verifies with it, and a release never is.
function qaLicense() {
  const b64 = (v) => Buffer.from(typeof v === 'string' ? v : JSON.stringify(v)).toString('base64url')
  const body = `${b64({ alg: 'EdDSA', typ: 'JWT' })}.${b64({
    // Not Teams by name: a key for Projects covers it.
    license: { type: 'polyform-noncommercial', serverName: 'localhost', addons: ['projects', 'webhook'] },
    iat: Math.floor(Date.now() / 1000),
  })}`
  const key = createPrivateKey(readFileSync(join(import.meta.dirname, 'license-qa.key')))
  return `${body}.${sign(null, Buffer.from(body), key).toString('base64url')}`
}

// The add-ons' settings for the run: a licensed edition, which they need,
// on, and caps low enough for a check to reach them.
const addOns = {
  // These checks sign their people in by the session AgentRQ's rig makes, which
  // holds only with a sign-in add-on on: AgentRQ's stand-in for one, so the
  // accounts stay where the rig writes them.
  AGENTRQ_QA_SIGNIN: 'true',
  // Off by default while an add-on signs people in; the checks use it too.
  AGENTRQ_AUTH_ROOT_LOGIN_ENABLED: 'true',
  AGENTRQ_LICENSE_EDITION: 'polyform-noncommercial',
  AGENTRQ_LICENSE_KEY: qaLicense(),
  AGENTRQ_TEAMS_ENABLED: 'true',
  // Low, so teams.spec.js reaches a team's daily cap of invitations.
  AGENTRQ_TEAMS_MAX_INVITES_PER_DAY: '2',
  AGENTRQ_PROJECTS_ENABLED: 'true',
  // Low, so team-projects.spec.js reaches a team's project cap.
  AGENTRQ_PROJECTS_MAX_PER_TEAM: '8',
  AGENTRQ_WEBHOOKS_ENABLED: 'true',
}

export default {
  ...agentrq,
  testDir: root,
  testMatch: '*/qa/*.spec.js',
  testIgnore: ['agentrq/**', 'node_modules/**'],
  outputDir: join(root, 'qa/test-results'),
  webServer: agentrq.webServer.map((s) => (s.name === 'backend' ? { ...s, env: { ...s.env, ...addOns } } : s)),
}
