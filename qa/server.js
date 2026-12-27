// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// A server of a check's own, for what the run's shared one cannot show: that
// one has AgentRQ's stand-in for a sign-in add-on.
import { spawn } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { mkdtempSync, rmSync } from 'node:fs'
import { createServer } from 'node:http'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { expect } from '../agentrq/qa/lib/fixtures.js'
import { goodKey } from '../agentrq/qa/lib/license.js'

export const listen = (server) => new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve(server.address().port)))
export const close = (server) => new Promise((resolve) => { server.close(resolve); server.closeAllConnections() })

// A server with the sign-in add-on on, the web app in it, and a database of its
// own. start(env) stops the one that runs and starts it again
// on the same database, as an operator's restart does.
export async function newServer() {
  const probe = createServer()
  const port = await listen(probe)
  await close(probe)
  const dir = mkdtempSync(join(tmpdir(), 'agentrq-qa-sign-in-'))
  const rootToken = randomBytes(24).toString('hex')
  const secrets = { AGENTRQ_AUTH_ROOT_ACCESS_TOKEN: rootToken, AGENTRQ_AUTH_JWT_SECRET: randomBytes(32).toString('hex'), AGENTRQ_SECRETS_ENCRYPTION_KEY: randomBytes(16).toString('hex') }
  const url = `http://localhost:${port}`
  let child
  const stop = async () => {
    if (!child || child.exitCode !== null || child.signalCode !== null) return
    const gone = new Promise((resolve) => child.once('exit', resolve))
    child.kill('SIGTERM')
    await gone
  }
  const start = async (env = { AGENTRQ_AUTHN_ENABLED: 'true' }) => {
    await stop()
    child = spawn(`exec ${process.env.QA_BACKEND_CMD}`, {
      cwd: dir, shell: true, stdio: ['ignore', 'ignore', process.env.QA_SERVER_LOGS ? 'inherit' : 'ignore'],
      env: {
        PATH: process.env.PATH, HOME: dir, PORT: String(port), AGENTRQ_BASE_URL: url, ...secrets,
        AGENTRQ_SQLITE_DSN: join(dir, 'agentrq.db'), AGENTRQ_STORAGE_DIR: dir,
        AGENTRQ_RATELIMIT_ENABLED: 'false', AGENTRQ_DDOS_ENABLED: 'false', AGENTRQ_TRUSTED_PROXIES: '127.0.0.1,::1',
        AGENTRQ_LICENSE_EDITION: 'commercial', AGENTRQ_LICENSE_KEY: goodKey, ...env,
      },
    })
    await expect.poll(async () => {
      if (child.exitCode !== null) throw new Error(`the server ended with ${child.exitCode}: run with QA_SERVER_LOGS=1`)
      return fetch(`${url}/api/v1/auth/config`).then((r) => r.status, () => 0)
    }, { timeout: 60_000 }).toBe(200)
  }
  return { url, rootToken, start, end: async () => { await stop(); rmSync(dir, { recursive: true, force: true }) } }
}
