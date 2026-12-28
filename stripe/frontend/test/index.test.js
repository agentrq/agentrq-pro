// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { describe, expect, it } from 'vitest'
import { keptAtDeletion } from '../../../agentrq/frontend/src/addons'
import addOn from '../index.js'

describe('the Stripe add-on', () => {
  it('says before a deletion what it keeps of who bought', () => {
    expect(addOn.name).toBe('stripe')
    expect(keptAtDeletion([addOn])).toBe('Billing records and what you agreed to before buying are kept for 7 years, without your name or email address. Stripe keeps the invoices, which have both.')
  })

  it('says before an organization is created that it needs a plan', () => {
    expect(addOn.newOrganizationNote).toBe('If it needs a plan before anything can run in it, choosing one comes next.')
  })
})
