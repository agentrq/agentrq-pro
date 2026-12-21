// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { createTask, unique } from '../../agentrq/qa/lib/app.js'
import { signInAs } from '../../agentrq/qa/lib/users.js'

// One account's export, downloaded as Export my data downloads it, brought
// into another account on the same server. The file is checked at once and
// shown for approval on the page, where cancelling imports nothing; approved,
// it is queued (202) and imported in the background. Each task keeps its id,
// so the exporting account's tasks, whose ids it holds, are left out and said
// so, while the workspace comes in new. The same file again is refused: it is
// no later than the file imported last. A file that is not the gzipped export
// is refused at once, on the API and on the page.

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
  const upload = (confirm) => other.request.post(`${API}/account/import${confirm ? '?confirm=true' : ''}`, { data: file, headers: { 'Content-Type': 'application/gzip' } })

  // On the page: checked and shown for approval; cancelled, nothing is kept.
  await other.goto('/settings?tab=profile')
  await expect(other.getByTestId('import-rules')).toContainText('Each task comes in once')
  await other.getByTestId('import-file').setInputFiles({ name: 'agentrq-export.json.gz', mimeType: 'application/gzip', buffer: file })
  await expect(other.getByTestId('import-plan')).toBeVisible()
  await expect(other.getByTestId('import-once')).toContainText('cannot be imported later')
  await expect(other.getByTestId('import-skipped')).toContainText(title)
  await other.getByTestId('import-cancel').click()
  await expect(other.getByTestId('import-plan')).toBeHidden()

  // The check says what it would do, and keeps nothing.
  const checked = await upload(false)
  expect(checked.status(), await checked.text()).toBe(200)
  const plan = await checked.json()
  expect(plan.status).toBe('checked')
  expect(plan.id).toBeUndefined()
  expect(plan.counts.workspaces, JSON.stringify(plan.counts)).toBeGreaterThanOrEqual(1)
  expect(plan.counts.skipped.join('\n')).toContain(`task "${title}" is left out: another account holds its id`)

  // Approved, it is queued.
  const imported = await upload(true)
  expect(imported.status(), await imported.text()).toBe(202)
  const job = await imported.json()
  expect(job.status).toBe('queued')
  expect(job.id).toBeTruthy()

  // The worker brings the workspace in, new, without the task another
  // account holds.
  const names = async () => (await (await other.request.get(`${API}/workspaces`)).json()).workspaces.map((w) => w.name)
  await expect.poll(names, { timeout: 30_000 }).toContain(workspace.name)
  const mine = (await (await other.request.get(`${API}/workspaces`)).json()).workspaces.find((w) => w.name === workspace.name)
  expect(mine.id).not.toBe(workspace.id)
  const tasks = await (await other.request.get(`${API}/workspaces/${mine.id}/tasks`)).json()
  expect(JSON.stringify(tasks)).not.toContain(title)

  // The same file again: no later than the file imported last.
  const again = await upload(false)
  expect(again.status()).toBe(422)
  expect((await again.json()).reasons.join('\n')).toContain('no later than the file you imported last')

  // A plain JSON file is refused at once, saying what to upload.
  const plain = await other.request.post(`${API}/account/import`, { data: '{"version":1}', headers: { 'Content-Type': 'application/json' } })
  expect(plain.status()).toBe(422)
  expect((await plain.json()).error.message).toBe('Upload the .json.gz file that Export my data downloads')

  // And on the page, under Export my data.
  const refused = other.waitForResponse((r) => r.url().endsWith(`${API}/account/import`) && r.request().method() === 'POST')
  await other.getByTestId('import-file').setInputFiles({ name: 'export.json', mimeType: 'application/json', buffer: Buffer.from('{"version":1}') })
  expect((await refused).status()).toBe(422)
  await expect(other.getByText('Upload the .json.gz file that Export my data downloads')).toBeVisible()
  await context.close()
})
