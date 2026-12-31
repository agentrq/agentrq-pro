// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { describe, expect, it, vi } from 'vitest'
import { british, changeable, changeSays, changeTo, deletion, features, headline, joinSays, lines, mostExtra, mostNow, nextSays, notice, orderedSays, orderFacts, orderOf, planCalled, plusTax, subscribed, unknownSays, waitingOf, waitingSays, whole } from '../billing'

const pro = { id: 2, name: 'Pro', agentsIncluded: 10, agentsMost: 500, seatMonth: 2000, seatYear: 20000, agentMonth: 100, agentYear: 0 }
const at = '2027-01-27T12:00:00Z', later = '2027-02-10T12:00:00Z'
const active = { status: 'active', plan: pro, period: 'month', seats: 1, people: 1, extraAgents: 5, seatAmount: 2000, agentAmount: 100, paidUntil: at }

describe('where an organization stands', () => {
  it.each([
    ['no decision', { status: 'undecided' }, 'No plan needed yet', 'Everything works as before.'],
    ['none', { status: 'none', closed: true }, 'No plan yet', 'Choose a plan to start working.'],
    ['none, and open', { status: 'none' }, 'No plan yet', 'Everything works without one for now.'],
    ['Free', { status: 'free', plan: { name: 'Free' } }, 'Free plan', 'You pay nothing for it.'],
    ['Free that ends', { status: 'free', plan: { name: 'Free' }, freeEndsAt: at }, 'Free plan', 'It ends on January 27, 2027.'],
    ['Beta', { status: 'free', plan: { name: 'Beta' } }, 'Beta plan', 'You pay nothing for it.'],
    ['a plan that is named so', { ...active, plan: { ...pro, name: 'Beta Plan' } }, 'Beta Plan', 'Active, paid by the month.'],
    ['Beta that ended', { status: 'freeEnded', closed: true, plan: { name: 'Beta' } }, 'No plan', 'Your Beta plan has ended. Choose a plan to go on working. Your data stays'],
    ['Free that ended', { status: 'freeEnded', closed: true, plan: { name: 'Free' } }, 'No plan', 'Your Free plan has ended. Choose a plan to go on working. Your data stays'],
    ['Free that ended, with a date for the data', { status: 'freeEnded', closed: true, deletesAt: later }, 'No plan', /Choose a plan to go on working\.$/],
    ['Free that ends, with a date for the data', { status: 'free', freeEndsAt: at, deletesAt: later, plan: { name: 'Free' } }, 'Free plan', /^It ends on January 27, 2027\. Choose a plan before then to go on working\. If you have none by February 10, 2027 at .+, your data is deleted from then on, and cannot be brought back\.$/],
    ['Free that ended, and open', { status: 'freeEnded' }, 'No plan', 'Your plan has ended. Everything works without one for now. Your data stays'],
    ['trial', { ...active, status: 'trial' }, 'Pro plan', /^Trial until January 27, 2027 at \d+:\d\d.*\. To pay nothing, cancel before then under Manage subscription\.$/],
    ['active', active, 'Pro plan', 'Active, paid by the month.'],
    ['past due', { ...active, status: 'pastDue', period: 'year' }, 'Pro plan', 'Paid by the year.'],
    ['cancelled', { ...active, endsAt: at }, 'Pro plan', 'Cancelled. It works until January 27, 2027'],
    ['cancelled for a later day', { ...active, endsAt: later }, 'Pro plan', 'Cancelled. It works until February 10, 2027, and is paid by the month until then.'],
    ['cancelled, with a payment open', { ...active, status: 'pastDue', endsAt: at }, 'Pro plan', 'Cancelled. It works until January 27, 2027. The open invoice is still to be paid.'],
    ['cancelled, and not paid', { ...active, status: 'unpaid', endsAt: at }, 'Pro plan', 'Cancelled. The open invoice is still to be paid.'],
    ['ended', { status: 'ended', closed: true, plan: pro, endedAt: at }, 'Cancelled', 'Your Pro subscription ended on January 27, 2027. Choose a plan to go on working. Your data is still here.'],
    ['ended, with a date', { status: 'ended', closed: true, plan: pro, endedAt: at, deletesAt: later }, 'Cancelled', /Choose a plan to go on working\.$/],
    ['ended, of a plan that is gone', { status: 'ended', closed: true, plan: null, endedAt: at }, 'Cancelled', 'Your subscription ended on'],
    ['ended, and open', { status: 'ended', plan: pro, endedAt: at }, 'Cancelled', 'Your Pro subscription ended on January 27, 2027. Everything works without one for now. Your data is still here.'],
    ['a plan that is gone', { ...active, plan: null }, 'Your plan', 'Active'],
    ['made in Stripe', { ...active, unknownPrice: true }, 'A subscription made in Stripe', 'Everything works as before.'],
  ])('%s', (_, b, title, says) => {
    const head = headline(b)
    expect(head.title).toBe(title)
    expect(head.says).toEqual(typeof says === 'string' ? expect.stringContaining(says) : expect.stringMatching(says))
  })

  it('names a plan as the emails do', () => {
    expect(['Free', 'Early access', 'Beta plan', 'Beta Plan', 'Plan', 'Free for now', 'The Basics', 'Our plan', 'Plan B', 'The plan'].map(planCalled))
      .toEqual(['Free plan', 'Early access plan', 'Beta plan', 'Beta Plan', 'Plan', 'plan "Free for now"', 'plan "The Basics"', 'plan "Our plan"', 'plan "Plan B"', 'plan "The plan"'])
    expect(headline({ status: 'freeEnded', plan: { name: 'The Basics' } }).says).toContain('Your plan "The Basics" has ended.')
  })

  it('says when the data is deleted, only where it is', () => {
    expect(deletion({ status: 'ended', endedAt: at })).toBe('')
    expect(deletion({ status: 'free', freeEndsAt: at, deletesAt: later })).toBe('') // the headline says it
    expect(deletion({ status: 'freeEnded', deletesAt: later })).toMatch(/^Your data is deleted from February 10, 2027/)
    expect(deletion({ status: 'ended', endedAt: at, deletesAt: later })).toMatch(/^Your data is deleted from February 10, 2027 at \d.*cannot be brought back.*choose a plan before then.*Each person in your organization can also export their own data/)
    const gone = { status: 'ended', endedAt: at, deletedAt: later }
    expect(deletion(gone)).toMatch(/^Your data was deleted on February 10, 2027 at \d.*you start anew\.$/)
    expect(headline(gone).says).not.toContain('still here')
  })

  it('says what is to be done about a payment, and nothing when it is well', () => {
    expect(notice(active)).toBe('')
    expect(notice({ ...active, status: 'pastDue' })).toContain('Stripe tries it again')
    expect(notice({ ...active, status: 'unpaid' })).toContain('stopped trying')
    expect(notice({ ...active, pendingUntil: at })).toMatch(/waits for its payment.*January 27, 2027 at \d/)
    expect(notice({ ...active, status: 'pastDue', unknownPrice: true })).toBe('')
  })

  it('is changed only while nothing waits, ends or is open', () => {
    expect([active, { ...active, status: 'trial' }].map(changeable)).toEqual([true, true])
    for (const no of [{ status: 'pastDue' }, { status: 'none' }, { unknownPrice: true }, { endsAt: at }, { next: {} }, { pendingUntil: at }, { changing: true }]) expect(changeable({ ...active, ...no })).toBe(false)
    expect([active, { status: 'free' }].map(subscribed)).toEqual([true, false])
  })
})

describe('what a plan allows', () => {
  const says = (plan, more) => lines({ ...active, plan: { ...pro, ...plan }, ...more }, null).slice(2)
  it('says how many agents run of those there may be, and how long finished tasks are kept', () => {
    expect(says({ limits: { agents: '3', data: '365' } }, { activeAgents: 7 })).toEqual([
      { label: 'Active agent connections', value: '7 of 15 active', under: '10 included, 5 additional agent connections for $5 a month' },
      { label: 'Finished tasks', value: 'Kept for 365 days' },
    ])
  })
  it('says with others in the organization what each has, and what all share', () => {
    expect(says({ limits: { agents: '3' } }, { people: 2, seats: 3, extraAgents: 0, activeAgents: undefined })).toEqual([{ label: 'Active agent connections', value: '10 for each user', under: '' }])
    const many = { people: 2, activeAgents: 7 }
    expect(says({ limits: { agents: '3' } }, many)).toEqual([{ label: 'Active agent connections', value: '10 for each user', under: 'You have 7 active. 5 additional agent connections for $5 a month, shared by everyone.' }])
    expect(says({ agentsIncluded: 0, limits: { agents: '3' } }, { people: 2, extraAgents: 0 })).toEqual([{ label: 'Active agent connections', value: '3 for each user', under: '' }])
    expect(says({ limits: { agents: '3' } }, { people: 2, activeAgents: 0, extraAgents: 0 })).toEqual([{ label: 'Active agent connections', value: '10 for each user', under: 'You have 0 active.' }])
  })
  it("has the server's number of agents where it says none, whatever the people", () => {
    expect(says({ agentsIncluded: 0, limits: { agents: '3' } }, { activeAgents: 0, seats: 4 })).toEqual([{ label: 'Active agent connections', value: '0 of 8 active', under: '3 included, 5 additional agent connections for $5 a month' }])
    expect(says({ agentsIncluded: 0, limits: { agents: 'unlimited', data: 'unlimited' } }, { activeAgents: 7 })).toEqual([
      { label: 'Active agent connections', value: '7 active', under: 'No limit, and 5 additional agent connections for $5 a month' }, { label: 'Finished tasks', value: 'Kept with no time limit' },
    ])
    expect(says({ agentsIncluded: 0, limits: { agents: 'unlimited' } })).toEqual([{ label: 'Active agent connections', value: 'No limit', under: '5 additional agent connections for $5 a month' }])
    expect(says({ agentsIncluded: 0, limits: { agents: 'unlimited' } }, { activeAgents: 7, extraAgents: 0 })).toEqual([{ label: 'Active agent connections', value: '7 active', under: 'There is no limit.' }])
  })
  it('says nothing of a plan that does not count while it is not paid', () => {
    const b = { ...active, status: 'unpaid', activeAgents: 1, plan: { ...pro, limits: { agents: '3', data: '30' } } }
    // After the people, as no payment comes by itself.
    expect(lines(b, null).slice(1)).toEqual([{ label: 'Additional agent connections', value: '5 additional agent connections for $5 a month', under: '' }])
  })
  it('keeps the extra agents that are paid for in sight while nothing is limited', () => {
    expect(says({ agentsIncluded: 0 })).toEqual([{ label: 'Additional agent connections', value: '5 additional agent connections for $5 a month', under: '' }])
    expect(says({ agentsIncluded: 0 }, { extraAgents: 0 })).toEqual([])
  })
  it('shows Free without a payment', () => {
    expect(lines({ status: 'free', plan: { name: 'Free', agentsIncluded: 2, limits: { data: '1' } }, seats: 1, extraAgents: 0, activeAgents: 1 }, null)).toEqual([
      { label: 'Active agent connections', value: '1 of 2 active', under: '' }, { label: 'Finished tasks', value: 'Kept for 1 day' },
    ])
  })
  it.each([
    [{ limits: { agents: '3', data: '365' } }, ['10 active agent connections per user', 'Additional agent connections for $1 a month each', 'Finished tasks are kept for 365 days']],
    [{ agentsIncluded: 0, agentMonth: 0, limits: { agents: '1' } }, ['Up to 1 active agent connection']],
    [{ agentsIncluded: 0, limits: { agents: 'unlimited' } }, ['As many active agent connections as you want']],
    [{ agentsIncluded: 0, agentMonth: 0 }, []],
  ])('is offered with it: %j', (plan, says) => expect(features({ ...pro, ...plan }, 'month')).toEqual(says))
})

describe('what is paid', () => {
  it('lists the next payment, the seats and the agents', () => {
    expect(lines(active, { amount: 2500, taxed: true })).toEqual([
      { label: 'Next payment', value: '$25.00 + tax on January 27, 2027', under: '' },
      { label: 'Seats', value: '1 of 1 seat taken', under: '1 seat for $20 a month + tax' },
      { label: 'Active agent connections', value: 'Up to 15', under: '10 included, 5 additional agent connections for $5 a month + tax' },
    ])
    expect(lines(active, { amount: 2500, taxed: true, currency: 'GBP' })[0].under).toBe('Paid in GBP, at the exchange rate of that day.')
    // None is added: no word about it.
    expect(lines(active, { amount: 2500, taxed: false })).toEqual([
      { label: 'Next payment', value: '$25.00 on January 27, 2027', under: '' },
      { label: 'Seats', value: '1 of 1 seat taken', under: '1 seat for $20 a month' },
      { label: 'Active agent connections', value: 'Up to 15', under: '10 included, 5 additional agent connections for $5 a month' },
    ])
  })
  it.each([
    [true, null, ' + tax where it applies'], [false, null, ''],
    // What Stripe says of the subscription counts more than the setting.
    [true, { taxed: false }, ''], [false, { taxed: true }, ' + tax'],
  ])('has tax on top: the setting %j, the next payment %j', (addsTax, payment, says) => expect(plusTax({ addsTax }, payment)).toBe(says))
  it('says nothing of tax beside what is paid while Stripe did not say', () => {
    expect(JSON.stringify(lines({ ...active, addsTax: true }, null))).not.toContain('tax')
  })
  it('counts for every seat, and names the day alone while the amount is not known', () => {
    expect(lines({ ...active, status: 'trial', seats: 2, extraAgents: 0 }, null)).toEqual([
      { label: 'First payment', value: 'When the trial ends', under: '' },
      { label: 'Seats', value: '1 of 2 seats taken', under: '2 seats for $40 a month' },
      { label: 'Active agent connections', value: 'Up to 20', under: '' },
    ])
  })
  // The day the trial ends stands in the heading's sentence, and only there.
  it('gives the first payment its amount once Stripe said it', () => {
    const [first] = lines({ ...active, status: 'trial' }, { amount: 2500, taxed: true })
    expect(first).toEqual({ label: 'First payment', value: '$25.00 + tax, when the trial ends', under: '' })
  })
  // Cancelled for a later day, as only Stripe's dashboard can: the headline
  // then says that, so the day of the first payment has to stand here.
  it('names the day of the first payment where the headline does not', () => {
    const [first] = lines({ ...active, status: 'trial', endsAt: later }, { amount: 2500, taxed: false })
    expect(first).toEqual({ label: 'First payment', value: '$25.00 on January 27, 2027', under: '' })
  })
  it.each([
    [{ seats: 3, people: 1, invited: 2 }, '3 of 3 seats taken: 1 person, 2 invited'],
    [{ seats: 5, people: 2, invited: 1 }, '3 of 5 seats taken: 2 people, 1 invited'],
    [{ seats: 2, people: 1, invited: 2 }, '3 in or invited, 2 seats: 1 person, 2 invited'],
  ])('counts who is invited as the Organization tab does: %j', (has, says) => expect(lines({ ...active, ...has }, null)[1].value).toBe(says))
  it.each([
    [{}, ''], [{ seats: 3, invited: 2 }, ''], [{ people: 4 }, ''],
    [{ invited: 2 }, '2 people are invited, and no seat is free: they can’t join yet. 2 more seats are needed.'],
    [{ seats: 2, invited: 2 }, '2 people are invited, and 1 seat is free: the first to say yes can join. 1 more seat is needed for everybody.'],
    // Seats that go with the next payment are given to nobody.
    [{ seats: 3, invited: 2, next: { seats: 2 } }, '2 people are invited, and 1 seat is free: the first to say yes can join. 1 more seat is needed for everybody.'],
    [{ invited: 1, next: { seats: 3 } }, '1 person is invited, and no seat is free: they can’t join yet. 1 more seat is needed.'],
    [{ invited: 1, next: {}, status: 'trial' }, '1 person is invited, and no seat is free: they can’t join yet. 1 more seat is needed.'],
    [{ invited: 1, status: 'pastDue' }, '1 person is invited, and no seat is free: they can’t join yet. 1 more seat is needed.'],
    // Nothing is counted without a plan that runs, or where nobody can say the number.
    [{ invited: 2, status: 'free', seats: 0 }, ''], [{ invited: 2, status: 'unpaid' }, ''], [{ invited: 2, seatsUnknown: true }, ''],
  ])('says who can join now, and how many seats there are too few: %j', (has, says) => expect(waitingSays({ ...active, ...has })).toBe(says))
  it.each([
    [{}, ''], [{ ordered: 2 }, ''], [{ ordered: 2, invited: 1 }, ''], [{ ordered: 2, invited: 2, seatsUnknown: true }, ''],
    [{ ordered: 2, invited: 2 }, 'An order for 2 seats is open on Stripe’s page. Until it is paid or runs out, no more than 2 people can be in.'],
    [{ ordered: 1, invited: 1 }, 'An order for 1 seat is open on Stripe’s page. Until it is paid or runs out, no more than 1 person can be in.'],
  ])('says who waits for an order that is not paid yet: %j', (has, says) => expect(orderedSays({ status: 'free', people: 1, seats: 1, ...has })).toBe(says))
  it('says why nobody new can join where the seats are not known', () => {
    expect(unknownSays(active)).toBe('')
    expect(unknownSays({ ...active, seatsUnknown: true })).toBe('How many seats there are is not known right now, so nobody new can join. Whoever is in stays.')
    expect(unknownSays({ ...active, seatsUnknown: true, unknownPrice: true })).toBe('What was bought in Stripe is of no plan here, so nobody new can join. Whoever is in stays.')
  })
  it.each([
    [1, 0, 1, ''], [1, undefined, 1, ''],
    [1, 2, 1, '2 people are invited. With 1 seat they can’t join yet.'], [1, 1, 1, '1 person is invited. With 1 seat they can’t join yet.'],
    [1, 3, 2, '3 people are invited. With 2 seats only 1 of them can join.'],
    [1, 2, 3, '2 people are invited. With 3 seats all of them can join.'], [1, 1, 2, '1 person is invited. With 2 seats they can join.'],
    [5, 2, 3, '2 people are invited. With 3 seats they can’t join yet.'],
  ])('says who can join: %i in, %j invited, %i seats', (people, invited, seats, says) => expect(joinSays({ people, invited }, seats)).toBe(says))
  it('says it with what a change costs, where somebody has to wait, as it is by then', () => {
    const says = (seats) => changeSays({ ...active, extraAgents: 0, invited: 9 }, { planId: 2, period: 'month', extraAgents: 0, seats }, { atOnce: true, due: 0, recurring: 6000, from: at, seats, people: 1, invited: 2 }).join(' ')
    expect(says(2)).toContain('2 people are invited. With 2 seats only 1 of them can join.')
    expect(says(3)).not.toContain('invited')
  })
  it('says when more have joined than there are seats', () => {
    expect(lines({ ...active, people: 3 }, null)[1]).toEqual({ label: 'Seats', value: '3 in or invited, 1 seat', under: '1 seat for $20 a month' })
  })
  it('says before the card what is paid first, when, and how not to', () => {
    vi.useFakeTimers({ now: new Date(2026, 11, 28, 12) })
    const sold = { ...pro, promises: { month: { newPrice: 'Told of it.', reminders: 'Before each.' }, year: { newPrice: 'Told of it.', reminders: '' } } }
    const now = Date.now(), tax = ' + tax'
    expect(orderFacts(sold, 'month', 3, { days: 14, tax, now, back: true })).toEqual([
      ['Due today', 'Nothing.', true],
      ['First payment', 'On January 11, 2027, if you start today: $60.00 + tax.', true],
      ['After that', 'The same every month, until you cancel.', true],
      ['At least', 'Nothing, if you cancel before the first payment.'],
      ['To cancel', 'Choose Manage subscription on this page, at any time before a payment.'],
      ['New price', 'Told of it.'],
      ['Reminders', 'Before each.'],
    ])
    // A year also says what it is by the month, and a server without email promises none.
    const facts = (o) => Object.fromEntries(orderFacts(sold, 'year', 1, { days: 0, tax: '', now, ...o }))
    expect(facts({})).toEqual({
      'Due today': '$200.00.', 'After that': 'The same every year, until you cancel. That is about $16.67 a month.', 'At least': '$200.00, if you cancel before the next payment.',
      'To cancel': expect.any(String), 'New price': 'Told of it.',
    })
    expect(facts({ tax, back: true })).toMatchObject({ 'Due today': '$200.00 + tax, less a credit if you have one.', 'After that': expect.stringMatching(/ That is about \$16\.67 a month, before tax\.$/) })
    expect(orderFacts(pro, 'month', 1, { days: 0, tax, now })).toHaveLength(4)
    vi.useRealTimers()
  })
  it.each([
    ['Europe/London', true], ['Europe/Belfast', true], ['GB', true], ['GB-Eire', true],
    ['Europe/Dublin', false], ['Europe/Isle_of_Man', false], ['America/New_York', false], ['Etc/GMT+5', false],
    ['UTC', null], ['Etc/UTC', null], ['Etc/GMT', null], ['GMT0', null], ['Etc/Unknown', null], ['Atlantic/Reykjavik', null], ['', null], [null, null],
  ])('takes a clock in %j to say that they live there: %j', (zone, uk) => expect(british({}, zone)).toBe(uk))
  it('goes by where whoever paid lives before any clock, and by the browser itself', () => {
    expect([british({ british: true }, 'Asia/Tokyo'), british({ british: false }, 'Europe/London')]).toEqual([true, false])
    expect([true, false, null]).toContain(british({}))
  })
  it('sends of the reminders what the page says, and nothing of an offer without promises', () => {
    const told = { newPrice: 'Told.', reminders: 'All.', remindersBritish: 'British.', remindersElsewhere: '' }
    const sent = (uk, promises = { month: told }) => orderOf({ offers: [] }, { ...pro, promises }, 'month', 1, uk)
    expect([true, false, null].map((uk) => sent(uk).remindersShown)).toEqual(['British.', '', 'All.'])
    expect(sent(true)).toMatchObject({ newPrice: 'Told.', reminders: 'All.' })
    expect(sent(true)).not.toHaveProperty('remindersBritish')
    // A server of the release before says them one way.
    expect(sent(true, { month: { newPrice: 'Told.', reminders: 'All.' } }).remindersShown).toBe('All.')
    expect(sent(true, {})).not.toHaveProperty('reminders')
  })
  it.each([['3', 3], [' 5 ', 5], ['2', null], ['6', null], ['', null], ['3.5', null], ['-4', null], ['four', null]])('reads %j as a number from 3 to 5', (text, n) => expect(whole(text, 3, 5)).toBe(n))
  it('counts the agents of all seats', () => {
    expect(features(pro, 'month', 3)[0]).toBe('10 active agent connections per user, 30 with 3 seats')
    expect(features(pro, 'month')[0]).toBe('10 active agent connections per user')
  })
  it('names no payment that does not come', () => {
    expect(lines({ ...active, endsAt: later }, null)[0].label).toBe('Next payment')
    for (const none of [{ endsAt: at }, { paidUntil: undefined }]) expect(lines({ ...active, ...none }, null).map((l) => l.label)).toEqual(['Seats', 'Active agent connections'])
    expect(lines({ ...active, status: 'unpaid' }, null).map((l) => l.label)).toEqual(['Seats', 'Additional agent connections'])
    for (const nothing of [{ status: 'none' }, { plan: null }, { unknownPrice: true }]) expect(lines({ ...active, ...nothing }, null)).toEqual([])
  })
})

describe('a change', () => {
  it('says what is to come', () => {
    expect(nextSays({ from: at, plan: pro, period: 'month', seats: 3, extraAgents: 1 })).toBe('From January 27, 2027 you have Pro with 3 seats and 1 additional agent connection, paid by the month.')
    expect(nextSays({ from: at, plan: pro, period: 'year', seats: 1, extraAgents: 0 })).toBe('From January 27, 2027 you have Pro with 1 seat, paid by the year.')
    expect(nextSays({ from: at, plan: null })).toContain('set up in Stripe')
  })
  it('takes the extra agents along as far as they are sold', () => {
    expect([mostExtra(pro, 'month', 2), mostExtra(pro, 'year', 2), mostExtra({ ...pro, agentsMost: 0 }, 'month', 1)]).toEqual([980, 0, 0])
    expect(changeTo(active, pro, 'year')).toEqual({ planId: 2, period: 'year', extraAgents: 0 })
    expect(changeTo(active, { ...pro, id: 3, agentsMost: 13 }, 'month')).toEqual({ planId: 3, period: 'month', extraAgents: 3 })
    // It pays for everybody there is by now.
    const grown = { ...active, people: 3, plan: { ...pro, agentsMost: 12 } }
    expect(changeTo(grown, { ...pro, id: 3, agentsMost: 11 }, 'month').extraAgents).toBe(3)
    expect([mostNow(grown), mostNow({ ...grown, people: 1 }), mostNow({ ...grown, seats: 4 })]).toEqual([6, 5, 8])
    // At the price that is theirs, also where the plan sells none any more.
    const older = { ...grown, extraAgents: 0, plan: { ...grown.plan, agentMonth: 0 } }
    expect([mostNow(older), mostNow({ ...older, agentAmount: 0 })]).toEqual([6, 0])
  })
  it('takes no extra agents to a plan without a limit, and sells none there', () => {
    for (const limits of [{ agents: 'unlimited' }, undefined]) {
      const free = { ...pro, id: 3, agentsIncluded: 0, limits }
      expect([mostExtra(free, 'month', 2), changeTo(active, free, 'month').extraAgents]).toEqual([0, 0])
      // Who has some can give them up.
      expect([mostNow({ ...active, plan: free }), mostNow({ ...active, plan: free, extraAgents: 0 })]).toEqual([5, 0])
    }
    expect(mostExtra({ ...pro, agentsIncluded: 0, limits: { agents: '3' } }, 'month', 1)).toBe(500)
  })
  it('is taken back by what is shown of it', () => {
    expect(waitingOf({ pendingUntil: at })).toEqual({ pendingUntil: at })
    expect(waitingOf({ next: { from: at, priceId: 'price_2', plan: pro, period: 'year', seats: 2, extraAgents: 4 } })).toEqual({ from: at, priceId: 'price_2', seats: 2, extraAgents: 4 })
  })
  it('says what extra agents cost with another plan or period, also to who takes none along', () => {
    const says = (b, change, more) => changeSays({ ...active, extraAgents: 0, ...b }, { extraAgents: 0, ...change }, { atOnce: true, due: 0, recurring: 6000, from: at, agentAmount: 900, ...more }).slice(2)
    expect(says({}, { planId: 3, period: 'month' }, { recurringTaxed: true })).toEqual(['An additional agent connection is $9 a month + tax then.'])
    expect(says({ plan: null }, { planId: 2, period: 'year' })).toEqual(['An additional agent connection is $9 a year then.'])
    expect(says({}, { planId: 2, period: 'year' })).toEqual(['An additional agent connection is $9 a year then.'])
    // The page says it beside the number, or the plan sells none.
    expect([says({}, { planId: 2, period: 'month' }), says({}, { planId: 3, period: 'month' }, { agentAmount: 0 })]).toEqual([[], []])
  })
  it('says what it costs, now and later', () => {
    const more = { planId: 2, period: 'month', extraAgents: 7 }
    expect(changeSays(active, more, { atOnce: true, due: 155, dueTaxed: true, recurring: 2700, recurringTaxed: true, from: at })).toEqual([
      'It counts at once, and you pay $1.55 + tax now: the new price, less what is left of what you have paid.', 'From January 27, 2027 it is $27.00 a month + tax.'])
    expect(changeSays(active, more, { atOnce: true, due: 155, dueTaxed: false, recurring: 2700, recurringTaxed: false, from: at }).join()).not.toContain('tax')
    // A credit left nothing but some of the tax.
    expect(changeSays(active, more, { atOnce: true, due: 0, dueTaxed: true, recurring: 2700, from: at })[0]).toContain('you pay $0.00 + tax now')
    for (const atOnce of [true, false]) expect(changeSays(active, more, { atOnce, due: 155, recurring: 2700, from: at }, 'GBP').at(-1)).toBe('You pay in GBP, each time at the exchange rate of that day.')
    expect(changeSays(active, more, { atOnce: true, due: 0, recurring: 2700, from: at })[0]).toBe('It counts at once, and you pay nothing now.')
    expect(changeSays(active, { planId: 3, period: 'year', extraAgents: 5 }, { atOnce: false, due: 0, recurring: 20000, from: later })).toEqual([
      'Until February 10, 2027 everything stays as it is. From then on you pay $200.00 a year. You can take it back until then.', 'It comes with your 5 additional agent connections.'])
    expect(changeSays({ ...active, plan: null }, { ...more, extraAgents: 0 }, { atOnce: false, recurring: 1, from: at })).toHaveLength(2)
  })
  it('says of a discount that it can end, and promises no price with it', () => {
    const ends = 'There is a discount on your subscription. One for a single payment is not in this estimate, and once a discount ends you pay more.'
    const more = { planId: 2, period: 'month', extraAgents: 7 }
    expect(changeSays(active, more, { atOnce: true, due: 0, recurring: 2700, recurringTaxed: true, from: at, discounted: true })).toEqual(['It counts at once, and you pay nothing now.', 'From January 27, 2027 Stripe estimates $27.00 a month + tax.', ends])
    expect(changeSays(active, more, { atOnce: false, recurring: 2700, from: at, discounted: true })).toEqual(['Until January 27, 2027 everything stays as it is. From then on Stripe estimates $27.00 a month. You can take it back until then.', ends])
  })
  it('says which extra agents are lost, and for whom else it pays', () => {
    const later1 = { atOnce: false, due: 0, recurring: 1, from: at, seats: 1 }
    const says = (b, change, quote = later1) => changeSays({ ...active, ...b }, { planId: 2, period: 'month', extraAgents: 5, ...change }, quote).slice(1)
    expect(says({}, { period: 'year', extraAgents: 0 })).toEqual(['Your 5 additional agent connections do not come along: none are sold with it.'])
    expect(says({ extraAgents: 1 }, { planId: 3, extraAgents: 0 })).toEqual(['Your 1 additional agent connection does not come along: none are sold with it.'])
    expect(says({}, { planId: 3, extraAgents: 3 })).toEqual(['Of your 5 additional agent connections only 3 can come along.'])
    expect(says({}, { period: 'year' })).toEqual([])
    expect(says({}, { extraAgents: 2 })).toEqual([])
    expect(says({ extraAgents: 0 }, { planId: 3, extraAgents: 0 })).toEqual([])
    expect(says({}, { extraAgents: 6 }, { ...later1, seats: 3 })).toEqual(['It is for 3 seats, as many as you are people now. You have paid for 1 so far.'])
    expect(says({}, { seats: 3 }, { ...later1, seats: 3 })).toEqual(['3 seats come with 30 active agent connections.'])
    expect(says({}, { seats: 1 })).toEqual(['1 seat comes with 10 active agent connections.'])
    expect(says({ people: 2 }, { seats: 3 }, { ...later1, seats: 3 })).toEqual(['Each user has 10 active agent connections of their own, however many seats there are.'])
    expect(says({ plan: { ...pro, agentsIncluded: 0 } }, { seats: 3 }, { ...later1, seats: 3 })).toEqual([])
  })
})
