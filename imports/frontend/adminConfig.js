// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The `imports` block of the server's config on the admin pages: a line of
// help for the block and each setting. It names no feature, so the sidebar
// lists it under Add-ons, with the other add-ons.
export const adminConfig = {
  help: {
    imports: 'Lets a person bring the file Export my data downloads into their account, from this server or another. The file is checked at once and imported in the background; the person is emailed when it is done.',
    'imports.enabled': 'Turns the imports add-on on: Settings › Profile › Your Data gets Import data. Off, the server has no import route; imports already queued wait until it is on again. Takes effect at the next start. Off by default.',
    'imports.licenseKey': 'A commercial license key for the add-on, which the page checks. Without one it still works, for noncommercial use only.',
    'imports.maxImportsPerDay': 'How many imports one account may start in any 24 hours; an upload refused at once is not counted. 0 is no cap. Counted in the database, so across all instances.',
  },
}
