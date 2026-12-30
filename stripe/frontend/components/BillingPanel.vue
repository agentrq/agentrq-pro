<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- Billing, a tab of the account's settings: the organization's plan with what
     it costs, and the plans it can take. How it is paid and the invoices are
     on Stripe's own pages, which lead back here with ?checkout=. -->
<template>
  <div data-test="settings-billing" class="space-y-8 animate-in fade-in slide-in-from-bottom-2 duration-300">
    <WaitingInvitations :invitations="invitations" />

    <LoadingState v-if="loading" class="py-20" :label="waiting ? SERVER_AWAY : undefined" />

    <div v-else-if="!billing" data-test="billing-failed" role="alert">
      <p :class="failed.status === 403 ? 'text-sm/6 text-quiet' : ERROR">{{ failed.message }}</p>
      <p v-if="failed.status === 403 && from" data-test="billing-from" class="mt-2 text-sm/6 text-quiet">You were sent here for one of your organizations, which may be another one than you work in now.</p>
      <button v-if="failed.status !== 403" type="button" data-test="billing-retry" :class="['mt-3', SECONDARY_BUTTON]" @click="start">Try again</button>
    </div>

    <template v-else>
      <section aria-labelledby="billing-plan" class="space-y-4">
        <div v-if="needs" role="alert" data-test="billing-notice"
          class="p-3 rounded-sm bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 flex flex-col sm:flex-row sm:items-center gap-3">
          <p class="flex-1 text-xs/5 text-red-700 dark:text-red-300 text-pretty">{{ needs }}</p>
          <button v-if="billing.pendingUntil" type="button" data-test="billing-take-back" :class="SECONDARY_BUTTON" class="shrink-0" :disabled="busy || billing.changing" @click="undo">Take it back</button>
          <button v-else type="button" data-test="billing-portal" :class="SECONDARY_BUTTON" class="shrink-0" :disabled="busy" @click="leave(openPortal)">Manage subscription</button>
        </div>
        <p v-if="deletes && !confirming" role="alert" data-test="billing-deletes" class="p-3 rounded-sm bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-xs/5 text-red-700 dark:text-red-300 text-pretty">{{ deletes }}</p>
        <TeamExports v-if="billing.closed && !billing.deletedAt && !confirming" />
        <div v-if="news" ref="said" role="status" data-test="billing-news" class="p-3 rounded-sm bg-gray-50 dark:bg-zinc-800/50 border border-line flex items-start gap-2.5">
          <svg v-if="news.good" class="w-4 h-5 shrink-0 text-emerald-700 dark:text-emerald-400" fill="none" viewBox="0 0 16 20" stroke="currentColor" stroke-width="2" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" d="M3 10.5l3.5 3.5L13 6.5" /></svg>
          <!-- Beside each other where there is room, else the link under the words. -->
          <div class="flex-1 min-w-0 flex flex-col sm:flex-row sm:items-start sm:gap-x-3">
            <p class="flex-1 text-xs/5 text-ink text-pretty">{{ news.says }}</p>
            <router-link v-if="news.begun" to="/" data-test="billing-begin" class="self-start sm:shrink-0 -mb-3 sm:mb-0 py-3 sm:py-0 text-xs/5 font-semibold underline text-ink">Open your workspaces</router-link>
          </div>
        </div>

        <p v-else-if="payment?.onItsWay && !confirming" role="status" data-test="billing-on-its-way" class="p-3 rounded-sm bg-gray-50 dark:bg-zinc-800/50 border border-line text-xs/5 text-ink text-pretty">{{ ON_ITS_WAY }}</p>

        <div v-if="stale || billing.changing" role="alert" data-test="billing-stale" class="p-3 rounded-sm bg-gray-50 dark:bg-zinc-800/50 border border-line flex flex-col sm:flex-row sm:items-center gap-3">
          <p class="flex-1 text-xs/5 text-ink text-pretty">{{ stale?.says ?? CHANGING }}</p>
          <button type="button" data-test="billing-look" :class="SECONDARY_BUTTON" class="shrink-0" :disabled="busy" @click="lookAgain">Look again</button>
        </div>

        <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
          <div class="min-w-0 flex-1 basis-64">
            <h2 id="billing-plan" class="text-base/7 font-semibold text-ink break-words">{{ confirming ? 'Almost there' : head.title }}</h2>
            <p class="text-sm/6 text-quiet text-pretty">{{ confirming ? 'Nothing else is needed from you.' : head.says }}</p>
            <p v-if="subscribed(billing)" data-test="billing-details" class="mt-1 text-xs/5 text-quiet text-pretty">Payment details and invoices are on Stripe's page.</p>
          </div>
          <button v-if="billing.hasCustomer && portal && !confirming && !(needs && !billing.pendingUntil)" type="button" data-test="billing-portal" :class="SECONDARY_BUTTON" class="shrink-0" :disabled="busy" @click="leave(openPortal)">{{ portal }}</button>
        </div>

        <p v-if="error" role="alert" data-test="billing-error" :class="ERROR">{{ error }}</p>

        <div v-if="queue && !confirming" role="status" data-test="billing-waiting" class="p-3 rounded-sm bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 flex flex-col sm:flex-row sm:items-center gap-3">
          <p class="flex-1 text-sm/6 text-amber-800 dark:text-amber-200 text-pretty">{{ queue }}</p>
          <button v-if="canChange" type="button" data-test="billing-add-seats" :class="SECONDARY_BUTTON" class="shrink-0" @click="toSeats">Add seats</button>
        </div>

        <p v-if="ordered && !confirming" role="status" data-test="billing-ordered" class="p-3 rounded-sm bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 text-sm/6 text-amber-800 dark:text-amber-200 text-pretty">{{ ordered }}</p>
        <div v-if="unknown && !confirming" role="status" data-test="billing-seats-unknown" class="p-3 rounded-sm bg-amber-50 dark:bg-amber-500/10 border border-amber-200 dark:border-amber-500/30 flex flex-col sm:flex-row sm:items-center gap-3">
          <p class="flex-1 text-sm/6 text-amber-800 dark:text-amber-200 text-pretty">{{ unknown }}</p>
          <button v-if="!stale && !billing.changing" type="button" data-test="billing-look-seats" :class="SECONDARY_BUTTON" class="shrink-0" :disabled="busy" @click="lookAgain">Look again</button>
        </div>

        <div v-if="billing.next && !billing.unknownPrice" data-test="billing-next" class="p-3 rounded-sm bg-gray-50 dark:bg-zinc-800/50 border border-line flex flex-col sm:flex-row sm:items-center gap-3">
          <p class="flex-1 text-xs/5 text-ink text-pretty">{{ nextSays(billing.next, billing.seats) }}</p>
          <button v-if="billing.next.plan" type="button" data-test="billing-take-back" :class="SECONDARY_BUTTON" class="shrink-0" :disabled="busy || billing.changing" @click="undo">Take it back</button>
        </div>

        <dl v-if="facts.length" class="border-t border-line">
          <div v-for="l in facts" :key="l.label" data-test="billing-line" class="py-3 border-b border-line grid gap-x-6 sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
            <dt class="text-sm/6 text-quiet">{{ l.label }}</dt>
            <dd class="text-sm/6 text-ink tabular-nums">{{ l.value }}<span v-if="l.under" class="block text-xs/5 text-quiet">{{ l.under }}</span></dd>
          </div>
        </dl>
        <p v-if="facts.length && payment?.discounted" data-test="billing-discounted" class="text-xs/5 text-quiet text-pretty">There is a discount on your subscription, and the payment shown is with whatever is left of it by then. Once it ends, you pay the prices shown here.</p>
      </section>

      <section v-if="canChange" aria-labelledby="billing-amounts" class="space-y-5">
        <div>
          <h2 id="billing-amounts" class="text-sm/6 font-bold text-ink">{{ most ? 'Seats and additional agent connections' : 'Seats' }}</h2>
          <p class="text-xs/5 text-quiet text-pretty">{{ billing.status === 'trial' ? 'A change counts at once, and nothing is paid before the trial is over.' : 'More count at once, and you pay for the rest of this period. Fewer count from the next payment on.' }} You see what it costs before anything changes.</p>
        </div>
        <div class="grid gap-x-8 gap-y-6 sm:grid-cols-2">
          <AmountForm id="billing-seats" label="Seats" unit="seats" :now="billing.seats" :least="leastSeats(billing)" :most="billing.seatsMost" :why="heldSays(billing)" :busy="busy" @ask="askSeats">Each is {{ money(billing.seatAmount) }} {{ each(billing.period) }}{{ tax }}{{ billing.plan.agentsIncluded ? `, with ${plural(billing.plan.agentsIncluded, 'active agent connection')}` : '' }}. Each user needs one{{ billing.invited ? ', and each open invitation holds one' : '' }}.</AmountForm>
          <AmountForm v-if="most" id="billing-extra" label="Additional agent connections" unit="" :now="billing.extraAgents" :most="most" :busy="busy" @ask="askAgents">Each is {{ money(billing.agentAmount) }} {{ each(billing.period) }}{{ tax }}, on top of those that come with the seats.</AmountForm>
        </div>
      </section>

      <p v-if="billing.canSubscribe && trialElsewhereSays(billing)" data-test="billing-trial-elsewhere" class="text-sm/6 text-quiet text-pretty">{{ trialElsewhereSays(billing) }}</p>

      <PlanOffers v-if="(canChange || billing.canSubscribe) && !confirming && offers.length" :key="`${billing.plan?.id} ${billing.period}`" :title="canChange ? 'Change your plan' : 'Choose a plan'"
        :offers="offers" :label="label" :current="canChange ? { id: billing.plan.id, period: billing.period } : null" :seats="canChange ? seatsNow(billing) : billing.people" :most="billing.seatsMost" :invited="canChange ? 0 : billing.invited" :pays="canChange ? null : (o, period, seats) => orderFacts(o, period, seats, { days: trial(billing, o), tax, now, back: billing.hasCustomer, uk: british(billing) })" :terms="billing.terms" :refunds="billing.refunds" :renewals="billing.renewals" :busy="busy" :discounts="!!(canChange ? payment?.discounted : billing.promotionCodes)" :start="wanted" @take="take">
        <template v-if="canChange">{{ tax && `All prices${tax}. ` }}You see what it costs before anything changes.</template>
        <template v-else>The prices are in US dollars. If you pay in another currency on Stripe's page, each payment follows the exchange rate of its day.</template>
      </PlanOffers>
      <p v-else-if="billing.canSubscribe && !confirming" data-test="billing-nothing" class="text-sm/6 text-quiet">There is no plan on sale right now.</p>
    </template>

    <ChangeDialog v-if="change" :title="change.title" :billing="billing" :change="change.to" :currency="payment?.currency" @close="closeChange" @changed="changed" />
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, shallowRef, useTemplateRef } from 'vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { noteAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import { ERROR, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchBilling, fetchNextPayment, openCheckout, openPortal, refreshBilling, refused, takeBack } from '../api'
import { british, by, changeable, changeTo, deletion, each, headline, heldSays, leastSeats, lines, mostNow, nextSays, notice, orderedSays, orderFacts, orderOf, paysNext, plusTax, portalSays, seatsNow, subscribed, trial, trialElsewhereSays, unknownSays, waitingOf, waitingSays } from '../billing'
import { money, plural } from '../money'
import { fetchMyInvitations } from '../../../authn/frontend/api'
import WaitingInvitations from '../../../authn/frontend/components/WaitingInvitations.vue'
import { useNow } from '../now'
import AmountForm from './AmountForm.vue'
import ChangeDialog from './ChangeDialog.vue'
import PlanOffers from './PlanOffers.vue'
import TeamExports from './TeamExports.vue'

// Stripe emails the receipt itself.
const ON_ITS_WAY = 'Your payment is on its way, which can take a few days. Everything works meanwhile, and you get the receipt by email when it has arrived.'

// How often, and how many times, Stripe is asked for a subscription that was
// just paid for.
const EVERY = 2000
const TIMES = 15

// What the page shows, whenever it is read anew.
const emit = defineEmits(['shown'])

// Shallow, so that it is the very answer that show compares with.
const billing = shallowRef(null)
const loading = ref(true)
// Those waiting for this person's answer.
const invitations = ref([])
// How long the page is held for them. A box that comes later moves the plans
// down, and a page that never comes is worse.
const PATIENCE = 2000
const failed = ref(null)
// What Stripe says of the next payment, null until then.
const payment = shallowRef(null)
// { says, good, begun }, of what the person has just done. begun is a new
// subscription, with which a closed account is open again.
const news = ref(null)
const said = useTemplateRef('said')
const error = ref('')
// { says, unsure }: Stripe could not be asked, so what is shown may be old. While
// it is unsure whether a change was made, none is offered.
const stale = ref(null)
// They came back from paying, and Stripe did not confirm it in time.
const unconfirmed = ref(false)
// While something of theirs is on its way to the server, or they are on theirs
// to Stripe.
const busy = ref(false)
const confirming = ref(false)
// The change that is asked about: { title, to }.
const change = ref(null)

const head = computed(() => headline(billing.value))
const queue = computed(() => waitingSays(billing.value))
const ordered = computed(() => orderedSays(billing.value))
const unknown = computed(() => unknownSays(billing.value))
const needs = computed(() => notice(billing.value))
// While what they paid may not show here, the way to Stripe stays.
const portal = computed(() => portalSays(billing.value) || (stale.value || unconfirmed.value ? 'Manage subscription' : ''))
const deletes = computed(() => deletion(billing.value))
const facts = computed(() => (confirming.value ? [] : lines(billing.value, payment.value)))
const tax = computed(() => plusTax(billing.value, payment.value))
const canChange = computed(() => changeable(billing.value) && !!billing.value.plan && !stale.value?.unsure)
const most = computed(() => mostNow(billing.value))
const now = useNow()
const offers = computed(() => billing.value.offers.filter((o) => o.seatMonth || o.seatYear))

function label(o, period) {
  if (canChange.value) return o.id === billing.value.plan.id ? `Pay ${by(period)}` : `Change to ${o.name}`
  return trial(billing.value, o) ? `Try it for ${plural(o.trialDays, 'day')}` : `Subscribe to ${o.name}`
}

const { read, waiting } = useServerWait()
// Apart from those: the loading line says the server is away for Billing alone.
const { read: readInvitations } = useServerWait()
let left = false
onUnmounted(() => {
  left = true
  window.removeEventListener('pageshow', returned)
  window.removeEventListener('focus', focused)
})

function show(b) {
  billing.value = b
  emit('shown', b)
  // Open again: the app stops saying that it is closed, and loads the rest.
  if (!b.closed) noteAccount(null)
  payment.value = null
}

// The payment is asked for at Stripe: once for what stays on the page.
async function price() {
  const b = billing.value
  if (!paysNext(b)) return
  // The page does without it: the day alone is shown then.
  const next = await fetchNextPayment().catch(() => null)
  if (billing.value === b) payment.value = next
}

// Shows what Stripe has. Where it cannot be asked the page says so. Of two that
// are under way the later one counts, and what was unsure stays that until
// Stripe has answered.
let asked = 0
let doubt = null
async function fresh(says, unsure = false) {
  if (unsure || !doubt?.unsure) doubt = { says, unsure }
  asked += 1
  const mine = asked
  const b = await refreshBilling().catch(() => null)
  if (mine !== asked) return
  if (!b) {
    stale.value = doubt
    return
  }
  show(b)
  stale.value = doubt = null
  price()
}
const OLD = 'Stripe could not be asked just now, so this may not be the newest.'
const CHANGING = 'A change is still being made. You can change something again once it is through, in a few minutes at most.'
const lookAgain = () => act(() => fresh(OLD))

// The first thing said to somebody who comes back. On a phone it would be below
// all the tabs.
async function greet(says) {
  news.value = { says }
  await nextTick()
  said.value.scrollIntoView({ block: 'center' })
}

// Asks Stripe until it has what was just paid for, which takes it a moment.
async function confirmed() {
  confirming.value = true
  await greet('Stripe is confirming your subscription. This page changes by itself, usually within a few seconds.')
  for (let i = 0; i < TIMES && !left; i += 1) {
    const b = await refreshBilling().catch(() => null)
    if (b && subscribed(b)) {
      show(b)
      // A payment from a bank account takes days, and can still fail.
      await price()
      confirming.value = false
      const says = payment.value?.onItsWay ? ON_ITS_WAY : 'Your subscription has begun. You can cancel at any time under Manage subscription.'
      news.value = { good: true, begun: true, says: b.status === 'trial' ? 'Your trial has begun.' : `Thank you. ${says}` }
      return
    }
    await new Promise((resolve) => { setTimeout(resolve, EVERY) })
  }
  confirming.value = false
  unconfirmed.value = true
  news.value = { says: 'Stripe has not confirmed your subscription yet. If you have paid, look here again in a few minutes. You need not pay again.' }
}

// By the month or by the year, as a link to this page says.
const wanted = new URL(window.location.href).searchParams.get('period') ?? ''
// What they come back from at Stripe: done, back or portal, and the organization
// it was for. This page may show another one by now.
let back = ''
let organization = null
// Whether it named one, also when this page cannot tell which one it shows.
const from = ref(false)

async function start() {
  loading.value = true
  failed.value = null
  // Read beside Billing, and tried again while the server is away. Where they
  // cannot be read, what was there stays.
  const invited = readInvitations(fetchMyInvitations).then((found) => { invitations.value = found }, () => {})
  let answer
  try {
    answer = await read(fetchBilling)
  } catch (e) {
    failed.value = e
  }
  await Promise.race([invited, new Promise((resolve) => { setTimeout(resolve, PATIENCE) })])
  if (left) return
  // Shown only now, with the box above it: what hangs off the answer would else
  // be drawn under the loading line, and jump.
  if (answer) show(answer)
  loading.value = false
  if (!billing.value) return
  const elsewhere = organization && organization !== billing.value.organizationId
  if (back === 'done' && !elsewhere) return confirmed()
  // An email about a subscription leads here with the organization alone.
  if (!back && elsewhere) await greet('This page shows the organization you work in now. Your email was about another one: nothing here changes that one.')
  if (back === 'done') await greet('You subscribed for another organization. This page shows the one you work in now.')
  // Whatever they did or paid at Stripe may not be here yet, however they came
  // back: nobody is told to pay what is paid.
  if (billing.value.hasCustomer) await fresh(OLD)
  // They may have paid in another window.
  if (back === 'back' && !elsewhere && billing.value.canSubscribe && !stale.value) greet('Nothing was charged.')
}

// Whether they were sent to Stripe.
let gone = false
function again() {
  gone = false
  if (!busy.value) return
  busy.value = false
  fresh(OLD)
}
// The browser shows the page as it was left when somebody goes back to it.
const returned = (e) => e.persisted && again()
// The desktop app opens Stripe's page in the browser, and this one stays.
const focused = () => gone && again()

onMounted(() => {
  window.addEventListener('pageshow', returned)
  window.addEventListener('focus', focused)
  const here = new URL(window.location.href)
  back = here.searchParams.get('checkout')
  organization = here.searchParams.get('organization')
  from.value = !!organization
  if (back || organization) {
    // Said once: not again when the page is loaded anew. The router keeps the
    // address in its state too, and would put it back.
    here.searchParams.delete('checkout')
    here.searchParams.delete('organization')
    window.history.replaceState({ ...window.history.state, current: here.pathname + here.search + here.hash }, '', here)
  }
  return start()
})

// What the person does: once at a time, and with what went wrong. Whoever is on
// the way to Stripe can do nothing more here: another page to pay on would end
// the one that opens.
async function act(does) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  news.value = null
  try {
    if (await does() === GONE) return
  } catch (e) {
    error.value = e.message
    // Something is another way than it is shown here.
    if (e.status === 409) await fresh(OLD)
  }
  busy.value = false
}

const GONE = Symbol('gone')
// Not for somebody who went elsewhere in the app meanwhile.
function go(url) {
  if (left) return
  gone = true
  window.location.assign(url)
  return GONE
}
const leave = (open) => act(async () => go(await open()))
const NOT_YET = 'Stripe could not be asked again, so it may not show here yet.'
const undo = () => act(async () => {
  try {
    await takeBack(waitingOf(billing.value))
  } catch (e) {
    if (!refused(e)) await fresh('Stripe could not be asked yet. The change may have been taken back, or not.', true)
    throw e
  }
  news.value = { good: true, says: 'Taken back. Everything stays as it is.' }
  await fresh(NOT_YET, true)
})

function take(offer, period, seats) {
  if (!canChange.value) return leave(() => openCheckout(orderOf(billing.value, offer, period, seats)))
  change.value = { title: offer.id === billing.value.plan.id ? `Pay for ${offer.name} ${by(period)}?` : `Change to ${offer.name}?`, to: changeTo(billing.value, offer, period) }
}

// To the field on this page where seats are added.
function toSeats() {
  const field = document.getElementById('billing-seats')
  field.scrollIntoView({ block: 'center' })
  field.focus({ preventScroll: true })
  field.select()
}

const ask = (title, amounts) => { change.value = { title, to: { planId: billing.value.plan.id, period: billing.value.period, extraAgents: billing.value.extraAgents, ...amounts } } }
const askSeats = (seats) => ask(`Change to ${plural(seats, 'seat')}?`, { seats })
const askAgents = (n) => ask(n ? `Change to ${plural(n, 'additional agent connection')}?` : 'Go on without additional agent connections?', { extraAgents: n })

function closeChange(seen) {
  change.value = null
  if (seen === 'old') act(() => fresh(OLD))
  if (seen === 'unsure') act(() => fresh('Stripe could not be asked yet. Your change may have been made, and paid. You can change something again once this is clear.', true))
}

function changed({ payUrl, atOnce }) {
  change.value = null
  act(async () => {
    if (payUrl) return go(payUrl)
    // It is made, whatever the next answer is.
    news.value = { good: true, says: atOnce ? 'Your plan is changed.' : 'Your change is planned.' }
    await fresh(NOT_YET, true)
  })
}
</script>
