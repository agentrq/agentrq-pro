// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** The admins' plans without their page: a form from a plan and back, and what a change means. */

import { describe, expect, it } from 'vitest'
import { contentsSay, copyOf, defaultSays, freeEnds, freeKeeps, freeSays, fromForm, keepsLess, kindsOf, limitChanges, lowered, NEW, newPrice, planChanged, prices, toForm } from '../plans'

const KINDS = [
  { key: 'agents', label: 'Active agent connections', least: 0, deletes: false },
  { key: 'machines', label: 'Machines', least: 0, deletes: false },
  { key: 'data', label: 'Data kept', unit: 'days', least: 1, deletes: true },
]
const FREE = { ...NEW, id: 1, name: 'Free', state: 'given' }
const PRO = { ...NEW, id: 2, name: 'Pro', state: 'onSale', position: 1, trialDays: 7, agentsIncluded: 10, agentsMost: 500, seatMonth: 2050, seatYear: 20000, agentMonth: 100, organizations: 2 }
const limits = { kinds: KINDS, defaults: [{ kind: 'agents', value: '5' }, { kind: 'data', value: '1000' }], plans: [{ id: 2, limits: [{ kind: 'machines', value: '3' }, { kind: 'data', value: 'unlimited' }] }] }
const kinds = kindsOf(limits)
const formOf = (over = {}, plan = PRO) => ({ ...toForm(plan, limits), ...over })
const errorsOf = (over, plan) => fromForm(formOf(over, plan), kinds).errors
const number = (n) => ({ how: 'number', number: n })

describe('a plan as a form', () => {
  it('has every number as text, and each limit as what was picked', () => {
    expect(formOf()).toMatchObject({ position: '1', trialDays: '7', agentsIncluded: '10', agentsMost: '500', seatMonth: '20.5', seatYear: '200', agentMonth: '1', agentYear: '' })
    expect(formOf().limits).toEqual({ machines: number('3'), data: { how: 'unlimited', number: '' } })
    expect(toForm(FREE, limits).limits.machines).toEqual({ how: 'default', number: '' })
    expect(toForm(FREE, null).limits).toEqual({})
    expect(toForm(FREE, { kinds: KINDS, defaults: [] }).limits.data.how).toBe('default')
  })

  it('is the same plan when nothing was typed', () => {
    for (const p of [FREE, PRO]) {
      const { plan, errors } = fromForm(formOf({}, p), kinds)
      expect([plan, errors]).toEqual([p, {}])
      expect(planChanged(plan, p)).toBe(false)
    }
    expect(planChanged(fromForm(formOf({ seatMonth: '20.51' }), kinds).plan, PRO)).toBe(true)
  })

  it('names what is wrong at its field', () => {
    expect(Object.keys(errorsOf({ trialDays: '-1', position: '1000001', seatMonth: '1,5', seatYear: '1.234', agentsIncluded: '0' }))).toEqual(['position', 'trialDays', 'agentsIncluded', 'seatMonth', 'seatYear'])
    expect(errorsOf({ agentsMost: '10' }).agentsMost).toContain('Additional agent connections have a price')
    expect(errorsOf({ agentsMost: 'x' }).agentsMost).toContain('digits only')
    for (const [typed, wrong] of [['', true], ['x', true], ['0', true], ['1000001', true], ['1', false]]) {
      expect(!!errorsOf({ limits: { machines: number('0'), data: number(typed) } })['limit-data']).toBe(wrong)
    }
  })

  it('has no more agents than are included while more have no price', () => {
    const most = (over, plan) => fromForm(formOf(over, plan), kinds).plan.agentsMost
    expect(most({ agentMonth: '', agentsMost: '' })).toBe(10)
    expect(most({ agentMonth: '', agentsMost: '20' })).toBe(20)
    expect(most({ agentsIncluded: '3' }, FREE)).toBe(3)
  })

  it('is copied as a new draft of its own', () => {
    const form = formOf({ name: ' Pro ' }), copy = copyOf(form)
    expect(copy).toMatchObject({ id: 0, revision: 0, organizations: 0, state: 'draft', name: 'Pro copy', seatMonth: '20.5' })
    copy.limits.machines.number = '9'
    expect(form.limits.machines.number).toBe('3')
    expect(copyOf(formOf({ name: 'x'.repeat(64) })).name).toHaveLength(64)
  })
})

describe('a change', () => {
  const was = formOf()

  it('has the limits that differ, each with what it was', () => {
    expect(limitChanges(formOf({ limits: { machines: number('03'), data: number('030') } }), was, kinds)).toEqual([{ kind: 'data', value: '30', was: 'unlimited' }])
    expect(limitChanges(formOf({ limits: { machines: { how: 'default', number: '3' }, data: was.limits.data } }), was, kinds)).toEqual([{ kind: 'machines', value: '__DEFAULT__', was: '3' }])
  })

  it('names what is less, but not what is deleted by its age', () => {
    const less = (over, included = 10, before = PRO, own = limits) => lowered(formOf(over), was, { agentsIncluded: included }, before, own).map((l) => `${l.key} ${l.label}: ${l.from} to ${l.to} (${l.value})`)
    expect(less({})).toEqual([])
    expect(less({}, 11)).toEqual([])
    expect(less({ limits: { machines: number('2'), data: number('1') } }, 4)).toEqual(['agents Active agent connections: 10 per user to 4 per user (4)', 'machines Machines: 3 to 2 (2)'])
    expect(less({ limits: { machines: number('4'), data: was.limits.data } })).toEqual([])
  })

  it('takes the system default for each person, where a plan says no number of agents', () => {
    const less = (from, to, system) => lowered(was, was, { agentsIncluded: to }, { ...PRO, agentsIncluded: from }, { ...limits, defaults: system ? [{ kind: 'agents', value: system }] : [] }).map((l) => `${l.from} to ${l.to} (${l.value})`)
    expect(less(10, 0, '5')).toEqual(['10 per user to 5 per user (0)'])
    expect(less(10, 0, '50')).toEqual([])
    expect(less(10, 0)).toEqual([])
    expect(less(0, 10, '50')).toEqual(['50 per user to 10 per user (10)'])
    expect(less(0, 10)).toEqual(['unlimited to 10 per user (10)'])
    expect(less(0, 50, '50')).toEqual([])
    expect(less(0, 0, '50')).toEqual([])
  })

  it('to Free deletes what the system kept for longer', () => {
    const keeps = (free, system, plans = [PRO, FREE]) => freeKeeps({ kinds: KINDS, defaults: system ? [{ kind: 'data', value: system }] : [], plans: [{ id: 1, limits: free ? [{ kind: 'data', value: free }] : [] }] }, plans)
    expect([keeps('30'), keeps('30', '31'), keeps('30', '30'), keeps('unlimited', '30'), keeps('', '30'), keeps('30', '', [PRO])]).toEqual([30, 30, 0, 0, 0, 0])
    // Those that had no plan keep everything now, whatever the system's limit.
    const all = (free, system) => freeKeeps({ kinds: KINDS, defaults: [{ kind: 'data', value: system }], plans: [{ id: 1, limits: free ? [{ kind: 'data', value: free }] : [] }] }, [FREE], true)
    expect([all('', '30'), all('30', '30'), all('60', '30'), all('unlimited', '30'), all('', 'unlimited')]).toEqual([30, 30, 60, 0, 0])
    expect([freeKeeps(null, [FREE]), freeKeeps({ ...limits, kinds: KINDS.slice(0, 2) }, [FREE])]).toEqual([0, 0])
  })

  it('say how the plan that an admin gives stands, by its name', () => {
    const says = (o) => freeSays({ admins: [], ...o }, 'Beta').plan
    expect([says({ status: 'free' }), says({ status: 'free', kept: true }), says({ status: 'free', endsAt: '2027-02-10T12:00:00Z' }), says({ status: 'freeEnded' }), says({ status: 'ended' }), says({ status: 'none' })])
      .toEqual(['Beta, no end', 'Keeps Beta for good', 'Beta until Feb 10, 2027', 'Beta has ended', 'Its subscription ended', 'No plan'])
  })

  it('say when Free ends', () => {
    const says = (freeEnding, freeEndsAt = '2027-02-10T12:00:00Z') => freeEnds({ freeEndsAt, freeEnding, freeEndsForAll: freeEnding === 3 })
    expect([says(3), says(2), says(1), says(undefined, null)]).toEqual(['Ends on Feb 10, 2027.', 'Ends on Feb 10, 2027 for 2 organizations.', 'Ends on Feb 10, 2027 for 1 organization.', ''])
  })

  it('says who keeps the old price, once there is a new one', () => {
    expect(newPrice(PRO, PRO, 'seat')).toBe('')
    expect(newPrice({ ...PRO, seatMonth: 1 }, { ...PRO, organizations: 0 }, 'seat')).toBe('')
    // Beside the prices it is about, and not where there was none before.
    expect([newPrice({ ...PRO, agentMonth: 1 }, PRO, 'seat'), newPrice({ ...PRO, agentYear: 1 }, { ...PRO, agentYear: 0 }, 'agent')]).toEqual(['', ''])
    expect(newPrice({ ...PRO, agentMonth: 1 }, PRO, 'agent')).toBe('A new price, also a lower one, is for new customers. Who subscribed at the old price keeps it. To change it for them, you have to do it in Stripe, and write to them 30 days before.')
    expect(newPrice({ ...PRO, seatMonth: 1 }, PRO, 'seat')).toBe('A new price, also a lower one, is for new customers. 2 organizations on this plan keep their price. To change it for them, you have to do it in Stripe, and write to them 30 days before.')
    expect(newPrice({ ...PRO, seatYear: 1 }, { ...PRO, organizations: 1 }, 'seat')).toBe('A new price, also a lower one, is for new customers. 1 organization on this plan keeps its price. To change it for them, you have to do it in Stripe, and write to them 30 days before.')
  })

  it('says it when finished tasks are kept for less time than on Free', () => {
    const [machines, data] = kinds
    const says = (picked, plans = [FREE, PRO], own = limits, over = {}) => keepsLess(formOf({ limits: { machines: picked, data: picked }, ...over }), data, own, plans)
    expect(says(number('999'))).toBe('Free keeps them for 1,000 days, which is longer.')
    for (const l of [number('1000'), number(''), { how: 'unlimited', number: '' }, { how: 'default', number: '' }]) expect(says(l)).toBe('')
    expect(says(number('9'), [PRO])).toBe('')
    expect(says(number('9'), undefined, undefined, { state: 'given' })).toBe('')
    expect(keepsLess(formOf(), machines, limits, [FREE])).toBe('')
    const own = (value) => ({ ...limits, plans: [{ id: 1, limits: [{ kind: 'data', value }] }] })
    expect(says(number('9'), undefined, own('unlimited'))).toBe('Free keeps them with no time limit, which is longer.')
    expect(says(number('9'), undefined, own('9'))).toBe('')
  })
})

it('says what the system default is', () => {
  expect(kinds.map((k) => defaultSays(limits, k))).toEqual(['The system default is unlimited.', 'The system default is 1,000 days.'])
  expect(defaultSays({ defaults: [{ kind: 'machines', value: '4' }] }, kinds[0])).toBe('The system default is 4.')
})

it('writes the prices of a plan', () => {
  expect([FREE, PRO, { ...PRO, seatMonth: 0 }].map(prices)).toEqual(['No price', '$20.50 a month, $200 a year', '$200 a year'])
})

it('says what is in an organization', () => {
  const none = { workspaces: 0, tasks: 0, files: 0, others: 0 }
  expect(contentsSay(none)).toBe('Nothing but what add-ons may keep for it.')
  expect(contentsSay({ ...none, files: 1 })).toBe('1 file, and what add-ons keep for it.')
  expect(contentsSay({ workspaces: 2, tasks: 3, files: 4, others: 5 })).toBe('2 workspaces, 3 tasks, 4 files and 5 other records, and what add-ons keep for it.')
})
