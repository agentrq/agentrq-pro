const { chromium, selectors } = require('@playwright/test')
selectors.setTestIdAttribute('data-test')
const { PORT, BOB, EVE, OUT, EXE } = process.env
const base = `http://localhost:${PORT}`

async function main() {
  const browser = await chromium.launch({ executablePath: EXE })
  const problems = []
  for (const [theme, width, height] of [['light', 1280, 1100], ['dark', 1280, 1100], ['light', 390, 844]]) {
    const open = async (token) => {
      const context = await browser.newContext({ viewport: { width, height }, colorScheme: theme })
      if (token) await context.addCookies([{ name: 'at', value: token, domain: 'localhost', path: '/' }])
      return context.newPage()
    }
    const shot = async (page, name) => {
      await page.waitForTimeout(700)
      await page.screenshot({ path: `${OUT}/${name}-${theme}-${width}.png`, animations: 'disabled' })
    }
    const each = async (name, run) => {
      try { await run() } catch (e) { problems.push(`${name} ${theme} ${width}: ${e.message.slice(0, 400)}`) }
    }
    for (const [name, token, says] of [['billing-deleted', BOB, 'Your data was deleted on'], ['billing-date', EVE, 'The person who created the organization']]) {
      await each(name, async () => {
        const page = await open(token)
        await page.goto(`${base}/billing`)
        try { await page.getByText(says).first().waitFor({ timeout: 8000 }) } catch (e) { await shot(page, `problem-${name}`); throw e }
        await page.getByText(says).first().scrollIntoViewIfNeeded()
        await shot(page, name)
        await page.context().close()
      })
    }
  }
  // One sign-in for all sizes: more of them are refused.
  const context = await browser.newContext({ viewport: { width: 1280, height: 860 }, colorScheme: 'light' })
  const admin = await context.newPage()
  const shot = async (name, theme, width) => {
    await admin.waitForTimeout(700)
    await admin.screenshot({ path: `${OUT}/${name}-${theme}-${width}.png`, animations: 'disabled' })
  }
  try {
    await admin.goto(`${base}/admin/login`)
    await admin.getByPlaceholder('Paste access token...').fill('rig-root-token-1234567890')
    await admin.getByRole('button', { name: 'Sign in' }).click()
    await admin.waitForURL(/\/admin\/(?!login)/, { timeout: 8000 })
    for (const [theme, width, height] of [['light', 1280, 860], ['dark', 1280, 860], ['light', 390, 844]]) {
      await admin.setViewportSize({ width, height })
      await admin.emulateMedia({ colorScheme: theme })
      await admin.goto(`${base}/admin/stripe?canceled=1`)
      await admin.getByTestId('canceled-list').waitFor({ timeout: 8000 })
      await shot('cancelled-list', theme, width)
      await admin.goto(`${base}/admin/stripe`)
      await admin.getByTestId('plans-none').click({ timeout: 8000 })
      await admin.getByTestId('plans-decide').waitFor()
      await shot('plans-dialog', theme, width)
    }
  } catch (e) {
    problems.push(`admin: ${e.message.slice(0, 400)}`)
    await shot('problem-admin', 'light', 1280)
  }
  await browser.close()
  console.log(problems.join('\n') || 'all pictures taken')
}
main()
