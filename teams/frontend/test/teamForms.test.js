// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** Teams' forms and settings pages keep to the look AgentRQ's own share. */
import { describe, it, expect } from 'vitest'
import { resolve } from 'node:path'

import { oddCancels, oldSettingsLooks, primariesNotLast, raisedRows, settingsTabCopies, vueSources } from '../../../agentrq/frontend/test/formRules.js'

const sources = vueSources(resolve(__dirname, '..'))
const settings = sources.filter(({ name }) => ['views/TeamSettingsView.vue', 'views/TeamNewView.vue'].includes(name))

describe('Teams\' forms', () => {
  it('put Cancel, borderless, before the primary', () => {
    // An invitation's Decline is a decision beside Accept, as Allow and Deny
    // are, not a way out of a form.
    expect(oddCancels(sources.filter(({ name }) => name !== 'views/InvitationsView.vue'))).toEqual([])
    expect(primariesNotLast(sources)).toEqual([])
  })

  it('switch between two things with SegmentedControl', () => {
    // Not a choice: Me | the team, where the team pill renames the team in
    // place and opens a menu.
    expect(raisedRows(sources)).toEqual(['components/TeamSwitcher.vue'])
  })

  it('draw settings with the shared tabs, fields and buttons', () => {
    expect(settings).toHaveLength(2)
    expect(settings.find(({ name }) => name.endsWith('TeamSettingsView.vue')).source).toContain('<SettingsTabs')
    expect(settingsTabCopies(sources)).toEqual([])
    expect(oldSettingsLooks(settings)).toEqual([])
  })
})
