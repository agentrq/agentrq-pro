// Copyright 2027 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { signInAs } from '../../agentrq/qa/lib/users.js'
import { openSidebar, unique } from '../../agentrq/qa/lib/app.js'

// The title row of a page is one line: the way back, the title and the buttons
// share a centre. AgentRQ puts that line on the one of the sidebar's arrow.

const API = '/api/v1'

async function ok(res, what) {
  if (!res.ok()) throw new Error(`${what} answered ${res.status()}: ${await res.text()}`)
  return res.status() === 204 ? null : res.json()
}

// How far apart the centres are, and what the title has for width.
const spread = (page, parts) => page.evaluate((names) => {
  const boxes = names.map((name) => document.querySelector(name)?.getBoundingClientRect())
  if (boxes.some((box) => !box?.height)) return { apart: Infinity, width: 0 }
  const centres = boxes.map((box) => box.top + box.height / 2)
  return { apart: Math.max(...centres) - Math.min(...centres), width: boxes[0].width }
}, parts)

test('the way back, the title and the buttons of a team\'s pages are on one line', async ({ browser }) => {
  const context = await browser.newContext()
  const page = await context.newPage()
  await signInAs(context, { email: `${unique('ada')}@qa.agentrq.local`, name: 'Ada' })
  const team = await ok(await page.request.post(`${API}/teams`, { data: { name: 'Platform' } }), 'creating the team')
  const version = async () => (await ok(await page.request.get(`${API}/teams/${team.id}`), 'reading the team')).version
  const { project } = await ok(await page.request.post(`${API}/teams/${team.id}/projects`, {
    data: { name: 'Team projects', status: 'ongoing', priority: 'high', issueKey: 'PLT', teamVersion: await version() },
  }), 'creating the project')
  await ok(await page.request.post(`${API}/teams/${team.id}/issues`, { data: { projectId: project.id, title: 'One line' } }), 'filing the issue')

  const at = (path) => `/teams/${team.id}${path}`
  const list = [at('/projects'), ['main h1', '[data-test="new-project"]']]
  const analytics = [at('/analytics'), ['main h1', '[data-test="team-analytics"]']]
  const onePage = [at(`/projects/${project.id}`), ['[data-test="project-title"]', '[data-test="project-back"]', '[data-test="project-edit"]']]
  const issue = [at('/issues/PLT-1'), ['[data-test="issue-heading"]', '[data-test="issue-project-crumb"]', '[data-test="issue-edit"]', '[data-test="issue-header"] [data-test="work-open"]']]
  // On the narrowest window with a sidebar an issue's title is under its row.
  for (const [width, pages] of [[768, [list, analytics, onePage]], [1100, [list, analytics, onePage, issue]], [1400, [list, analytics, onePage, issue]]]) {
    await page.setViewportSize({ width, height: 900 })
    for (const [path, parts] of pages) {
      await page.goto(path)
      await openSidebar(page)
      await expect.poll(async () => (await spread(page, parts)).apart, { message: `the title row of ${path} at ${width}px` }).toBeLessThanOrEqual(1)
      expect((await spread(page, parts)).width, `room for the title of ${path} at ${width}px`).toBeGreaterThan(60)
    }
  }
  await context.close()
})
