// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The add-on as the app registers it: its name, its part of Your Data, and its admin block. */

import { describe, it, expect } from 'vitest'
import { isReactive, ref } from 'vue'
import imports from '../index.js'
import ImportData from '../components/ImportData.vue'
import { adminConfig } from '../adminConfig'
import { accountDataParts, adminConfig as allAdminConfig } from '../../../agentrq/frontend/src/addons'

describe('the imports add-on', () => {
  it('is the server add-on\'s name, with Import data in Your Data', () => {
    expect(imports.name).toBe('imports')
    expect(accountDataParts([imports])).toEqual([ImportData])
    // The app keeps the add-ons in a ref: the component stays as it is.
    expect(isReactive(ref([imports]).value[0].accountDataParts[0])).toBe(false)
  })

  it('words its block on the admin config page, naming no feature', () => {
    expect(imports.adminConfig).toBe(adminConfig)
    const merged = allAdminConfig([imports])
    expect(merged.features).toEqual([])
    expect(Object.keys(merged.help)).toEqual(['imports', 'imports.enabled', 'imports.licenseKey', 'imports.maxImportsPerDay'])
  })
})
