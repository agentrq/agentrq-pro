// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { test, expect } from '../../agentrq/qa/lib/fixtures.js'
import { unique } from '../../agentrq/qa/lib/app.js'
import { signInAs } from '../../agentrq/qa/lib/users.js'

// A milestone's progress, from the real server: Ada's project has Beta and
// GA, issues under each and one on none, one of Beta's rejected. The
// Overview's rows count completed out of all but rejected, and the Issues
// tab's Milestones layout groups the issues in the milestones' order, No
// milestone last, each with the same counts. Bea completes, moves and
// deletes issues, and Ada's open page follows each with no reload.

const API = '/api/v1'

async function ok(res, what) {
  if (!res.ok()) throw new Error(`${what} answered ${res.status()}: ${await res.text()}`)
  return res.status() === 204 ? null : res.json()
}

const versionOf = async (page, teamId) => (await ok(await page.request.get(`${API}/teams/${teamId}`), 'reading the team')).version
const theme = (page, dark) => page.evaluate((d) => {
  localStorage.setItem('theme', d ? 'dark' : 'light')
  document.documentElement.classList.toggle('dark', d)
}, dark)
async function shots(page, name) {
  // One closed makes the next the first, and one may go by itself.
  const dismiss = page.getByRole('button', { name: 'Dismiss' })
  for (let n = await dismiss.count(); n > 0; n--) await dismiss.first().click({ timeout: 1000 }).catch(() => {})
  await page.waitForTimeout(500)
  await page.screenshot({ path: test.info().outputPath(`${name}-light.png`), animations: 'disabled' })
  await theme(page, true)
  await page.waitForTimeout(250)
  await page.screenshot({ path: test.info().outputPath(`${name}-dark.png`), animations: 'disabled' })
  await theme(page, false)
}
// Issue creation is limited per account: wait out a 429 and try again.
async function file(page, teamId, data) {
  for (let i = 0; i < 20; i += 1) {
    const res = await page.request.post(`${API}/teams/${teamId}/issues`, { data })
    if (res.status() !== 429) return (await ok(res, `creating ${data.title}`)).issue
    await page.waitForTimeout(6000)
  }
  throw new Error(`creating ${data.title} kept answering 429`)
}
const milestoneCount = (page, name) => page.getByTestId('milestone-row').filter({ has: page.getByText(name, { exact: true }) }).getByTestId('progress-count')
const groupCount = (page, name) => page.locator('[data-test^=issue-group-]').filter({ has: page.getByTestId('issue-group-name').getByText(name, { exact: true }) }).getByTestId('progress-count')

test("milestones show their progress, the Issues tab groups by milestone, and both follow a teammate's changes live", async ({ browser }) => {
  test.setTimeout(300_000)
  const adaContext = await browser.newContext({ viewport: { width: 1400, height: 900 } })
  const beaContext = await browser.newContext({ viewport: { width: 1400, height: 900 } })
  const ada = await adaContext.newPage()
  const bea = await beaContext.newPage()
  await signInAs(adaContext, { email: `${unique('ada')}@qa.agentrq.local`, name: 'Ada' })
  const beaWho = await signInAs(beaContext, { email: `${unique('bea')}@qa.agentrq.local`, name: 'Bea' })

  const team = await ok(await ada.request.post(`${API}/teams`, { data: { name: 'Platform' } }), 'creating the team')
  const sent = await ok(await ada.request.post(`${API}/teams/${team.id}/invitations`, { data: { email: beaWho.email, version: await versionOf(ada, team.id) } }), 'inviting Bea')
  await ok(await bea.request.post(`${API}/invitations/accept`, { data: { token: sent.link.split('#')[1] } }), 'Bea accepting')
  const created = await ok(await ada.request.post(`${API}/teams/${team.id}/projects`, {
    data: { name: 'Launch', status: 'ongoing', issueKey: 'PLT', teamVersion: await versionOf(ada, team.id) },
  }), 'creating the project')
  const projectId = created.project.id
  const project = `${API}/teams/${team.id}/projects/${projectId}`
  const beta = await ok(await ada.request.post(`${project}/milestones`, { data: { name: 'Beta' } }), 'adding Beta')
  const ga = await ok(await ada.request.post(`${project}/milestones`, { data: { name: 'GA' } }), 'adding GA')

  const seed = [
    { title: 'Sign in', status: 'completed', milestoneId: beta.id },
    { title: 'Sign out', status: 'ongoing', milestoneId: beta.id },
    { title: 'Remember me', status: 'rejected', milestoneId: beta.id },
    { title: 'Billing', status: 'notstarted', milestoneId: ga.id },
    { title: 'Docs site', status: 'backlog', milestoneId: ga.id },
    { title: 'Tidy the backlog', status: 'backlog' },
  ]
  const issues = []
  for (const i of seed) issues.push(await file(ada, team.id, { projectId, ...i }))
  const [, signOut, , billing, docs] = issues

  // The server answers the counts: this read once said 0 / 0 for both.
  const detail = await ok(await ada.request.get(project), 'reading the project')
  expect(detail.milestones.map((m) => [m.name, m.done, m.total])).toEqual([['Beta', 1, 2], ['GA', 0, 2]])

  // The Overview's rows.
  await ada.goto(`/teams/${team.id}/projects/${projectId}`)
  await expect(milestoneCount(ada, 'Beta')).toHaveText('1 / 2')
  await expect(milestoneCount(ada, 'GA')).toHaveText('0 / 2')
  await shots(ada, 'ms-overview')

  // Bea completes Sign out: Beta is reached, on Ada's page with no reload.
  await ok(await bea.request.patch(`${API}/teams/${team.id}/issues/${signOut.id}`, { data: { status: 'completed', version: signOut.version } }), 'completing Sign out')
  await expect(milestoneCount(ada, 'Beta')).toHaveText('2 / 2')
  await expect(ada.getByTestId('milestone-row').filter({ hasText: 'Beta' }).getByTestId('milestone-flag')).toHaveAttribute('fill-opacity', '1')
  await shots(ada, 'ms-overview-live')

  // The Issues tab, by milestone: Beta, GA, then No milestone.
  await ada.goto(`/teams/${team.id}/projects/${projectId}?tab=issues`)
  await ada.getByTestId('view-milestones').click()
  await expect(ada.getByTestId('issue-group-name')).toHaveText(['Beta', 'GA', 'No milestone'])
  await expect(groupCount(ada, 'Beta')).toHaveText('2 / 2')
  await expect(groupCount(ada, 'GA')).toHaveText('0 / 2')
  await expect(ada.getByTestId('issue-group-count')).toHaveText(['3', '2', '1'])
  await shots(ada, 'ms-issues')

  // Bea moves Billing to Beta: both groups follow, rows and counts.
  await ok(await bea.request.patch(`${API}/teams/${team.id}/issues/${billing.id}`, { data: { milestoneId: beta.id, version: billing.version } }), 'moving Billing')
  await expect(groupCount(ada, 'Beta')).toHaveText('2 / 3')
  await expect(groupCount(ada, 'GA')).toHaveText('0 / 1')
  await expect(ada.getByTestId('issue-group-count')).toHaveText(['4', '1', '1'])

  // Bea deletes Docs site: GA has no issue left, so no group.
  await ok(await bea.request.delete(`${API}/teams/${team.id}/issues/${docs.id}?version=${docs.version}`), 'deleting Docs site')
  await expect(ada.getByTestId('issue-group-name')).toHaveText(['Beta', 'No milestone'])

  // A filter still applies: a search narrows the groups to the one it finds.
  await ada.getByTestId('issue-search').fill('Billing')
  await expect(ada.getByTestId('issue-group-name')).toHaveText(['Beta'])
  await expect(ada.getByTestId('issue-row')).toHaveCount(1)
  await shots(ada, 'ms-issues-filtered')

  // On a phone the layouts fold to icons, and each heading keeps its meter.
  await ada.getByTestId('issue-search').fill('')
  await ada.setViewportSize({ width: 390, height: 844 })
  await expect(groupCount(ada, 'Beta')).toHaveText('2 / 3')
  await shots(ada, 'ms-issues-phone')

  await adaContext.close()
  await beaContext.close()
})
