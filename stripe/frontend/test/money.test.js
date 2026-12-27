// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { expect, it } from 'vitest'
import { money, plural, yearOff } from '../money'

it('writes cents as dollars', () => {
  expect([0, 2000, 2050, 123456].map(money)).toEqual(['$0', '$20', '$20.50', '$1,234.56'])
})

it('counts one and many', () => {
  expect([plural(1, 'person', 'people'), plural(2, 'person', 'people'), plural(1200, 'agent')]).toEqual(['1 person', '2 people', '1,200 agents'])
})

it('says what a year saves', () => {
  expect(yearOff({ seatMonth: 2000, seatYear: 20000 })).toBe('2 months off')
  expect(yearOff({ seatMonth: 2000, seatYear: 23000 })).toBe('$10 off')
  for (const none of [{ seatMonth: 2000, seatYear: 24000 }, { seatMonth: 0, seatYear: 20000 }, { seatMonth: 2000, seatYear: 0 }]) expect(yearOff(none)).toBe('')
})
