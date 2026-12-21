// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { createTask, unique } from '../../agentrq/qa/lib/app.js'
import { signInAs } from '../../agentrq/qa/lib/users.js'

// One account's export, downloaded as Export my data downloads it, brought
// into another account: checked at once (202), imported in the background,
// and its workspace and task there once the worker ran. A file that is not
// the gzipped export is refused at once, on the API and on the page.

const API = '/api/v1'

test('an account\'s export comes into another account', async ({ page, browser, workspace }) => {
  const title = unique('qa-import')
  await createTask(page, workspace.id, title)
  const exported = await page.request.get(`${API}/account/export`)
  expect(exported.status(), 'the export').toBe(200)
  const file = await exported.body()

  const context = await browser.newContext()
  const other = await context.newPage()
  await signInAs(context, { email: `${unique('ida')}@qa.agentrq.local`, name: 'Ida Importer' })

  const imported = await other.request.post(`${API}/account/import`, { data: file, headers: { 'Content-Type': 'application/gzip' } })
  expect(imported.status(), await imported.text()).toBe(202)
  const job = await imported.json()
  expect(job.status).toBe('queued')
  expect(job.id).toBeTruthy()
  expect(job.counts.workspaces, JSON.stringify(job.counts)).toBeGreaterThanOrEqual(1)
  expect(job.counts.tasks).toBeGreaterThanOrEqual(1)

  // The worker brings it in: the workspace, by its name, and its task.
  const names = async () => (await (await other.request.get(`${API}/workspaces`)).json()).workspaces.map((w) => w.name)
  await expect.poll(names, { timeout: 30_000 }).toContain(workspace.name)
  const mine = (await (await other.request.get(`${API}/workspaces`)).json()).workspaces.find((w) => w.name === workspace.name)
  expect(mine.id).not.toBe(workspace.id)
  const tasks = await (await other.request.get(`${API}/workspaces/${mine.id}/tasks`)).json()
  expect(JSON.stringify(tasks)).toContain(title)

  // A plain JSON file is refused at once, saying what to upload.
  const plain = await other.request.post(`${API}/account/import`, { data: '{"version":1}', headers: { 'Content-Type': 'application/json' } })
  expect(plain.status()).toBe(422)
  expect((await plain.json()).error.message).toBe('Upload the .json.gz file that Export my data downloads')

  // And on the page, under Export my data.
  await other.goto('/settings?tab=profile')
  await expect(other.getByTestId('import-data')).toBeVisible()
  const refused = other.waitForResponse((r) => r.url().endsWith(`${API}/account/import`) && r.request().method() === 'POST')
  await other.getByTestId('import-file').setInputFiles({ name: 'export.json', mimeType: 'application/json', buffer: Buffer.from('{"version":1}') })
  expect((await refused).status()).toBe(422)
  await expect(other.getByText('Upload the .json.gz file that Export my data downloads')).toBeVisible()
  await context.close()
})
