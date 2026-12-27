// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { openSidebar, unique, watchTraffic } from '../../agentrq/qa/lib/app.js'

// The Me | Team switch keeps the page on screen: Kanban, Pano, a workspace
// shared under its name. With no such page it returns to the last one seen
// there in this tab.

const API = '/api/v1'

async function ok(res, what) {
  if (!res.ok()) throw new Error(`${what} answered ${res.status()}: ${await res.text()}`)
  return res.json()
}

// AgentRQ draws entries of its own for Teams and Projects, which say they are
// in Pro, on a server that lacks them. This one has both.
test('a server that has Teams draws its own switch, never the Pro entries', async ({ page }) => {
  const traffic = watchTraffic(page)
  const user = await ok(await page.request.get(`${API}/auth/user`), 'reading the user')
  expect(user.linkedAddons).toEqual(expect.arrayContaining(['teams', 'projects']))
  await page.goto('/kanban')
  await openSidebar(page)

  await expect(page.getByTestId('team-switcher')).toBeVisible()
  await expect(page.getByTestId('pro-team-switch')).toHaveCount(0)
  await expect(page.getByTestId('pro-projects')).toHaveCount(0)

  traffic.expectClean()
})

test('switching between Me and a team keeps the page, else returns to the last one there', async ({ page, workspace }) => {
  const team = await ok(await page.request.post(`${API}/teams`, { data: { name: unique('Core') } }), 'creating the team')
  await ok(await page.request.put(`${API}/workspaces/${workspace.id}/shares/${team.id}`, { data: { version: team.version } }), 'sharing the workspace')

  // By name from the menu: other specs' teams may come first.
  const toTeam = async () => {
    await page.getByTestId('switch-menu').click()
    await page.getByRole('menuitem').filter({ hasText: team.name }).click()
  }
  const toMe = () => page.getByTestId('switch-me').click()
  const open = async (path) => {
    await page.goto(path)
    // The switch reads the app's route, which is still / while the page's own
    // files load. The address bar has the path already.
    await expect.poll(() => page.evaluate(() => document.querySelector('#app')?.__vue_app__?.config.globalProperties.$route.path)).toBe(path)
    await openSidebar(page)
  }
  const at = (path) => expect.poll(() => {
    const url = new URL(page.url())
    return url.pathname + url.search
  }).toBe(path)

  await open('/kanban')
  await toTeam()
  await at(`/teams/${team.id}/kanban`)
  await page.screenshot({ path: test.info().outputPath('team-kanban.png'), animations: 'disabled' })
  await toMe()
  await at('/kanban')

  await open('/pano')
  await toTeam()
  await at(`/teams/${team.id}/pano`)
  await page.screenshot({ path: test.info().outputPath('team-pano.png'), animations: 'disabled' })
  await toMe()
  await at('/pano')

  await open(`/workspaces/${workspace.id}`)
  await toTeam()
  await at(`/teams/${team.id}/tasks/active?workspace=${encodeURIComponent(workspace.name)}`)
  await page.screenshot({ path: test.info().outputPath('team-workspace.png'), animations: 'disabled' })
  await page.getByRole('link', { name: 'Back to Me' }).click()
  await at(`/workspaces/${workspace.id}`)

  // No page like it on the other side: the last one seen there.
  await open(`/teams/${team.id}/analytics`)
  await toMe()
  await at(`/workspaces/${workspace.id}`)
  await open('/machines')
  await toTeam()
  await at(`/teams/${team.id}/analytics`)
})
