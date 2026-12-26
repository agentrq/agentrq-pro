// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { describe, expect, it } from 'vitest'
import addOn from '../index.js'

describe('the authorization add-on', () => {
  it('registers under the name the server knows it by, with its settings alone', () => {
    expect(Object.keys(addOn)).toEqual(['name', 'adminConfig'])
    expect(addOn.name).toBe('authz')
  })

  it('is called by its name on the config page', () => {
    expect(addOn.adminConfig.titles).toEqual({ authz: 'Authorization' })
  })

  it('says what the block and its switch do, and what it needs', () => {
    expect(Object.keys(addOn.adminConfig.help)).toEqual(['authz', 'authz.enabled'])
    expect(addOn.adminConfig.help.authz).toContain('needs the Sign-in add-on on')
    expect(addOn.adminConfig.help['authz.enabled']).toContain('AGENTRQ_AUTHZ_ENABLED')
  })
})
