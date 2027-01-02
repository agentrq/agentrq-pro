<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The admins' Plans page: the plans organizations can have, and one of them,
     named by ?plan= as its id or 'new'. AgentRQ keeps the plans, and makes them
     in Stripe when they are saved. -->
<template>
  <AdminLayout fill>
    <div class="flex flex-col w-full flex-1 min-h-0">
      <div class="w-full px-4 py-2 mb-6 shrink-0 flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
        <div class="min-w-0 flex-1 basis-60">
          <h1 class="text-lg md:text-2xl font-black text-gray-800 dark:text-zinc-200 break-words leading-tight">
            <template v-if="plan || others"><button type="button" data-test="plans-back" :disabled="saving" class="text-quiet hover:text-ink rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25" @click="open()">Plans</button><span aria-hidden="true" class="mx-1.5 text-quiet">/</span></template>{{ title }}
          </h1>
          <p class="text-xs text-gray-500 dark:text-zinc-400 mt-0.5">{{ about }}</p>
        </div>
        <PageActionButton v-if="answer && !plan && !others" data-test="plan-new" @click="open('new')">New plan</PageActionButton>
        <button v-else-if="plan?.state === 'given' && !ending" type="button" data-test="plan-end-free" :disabled="saving" :class="COMPACT_SECONDARY_BUTTON" class="shrink-0" @click="router.push({ query: { plan: plan.id, ending: 1 } })">End {{ plan.name }}</button>
        <div v-else-if="plan?.id && plan.state !== 'given'" class="flex gap-2 shrink-0">
          <button v-if="!plan.organizations" type="button" data-test="plan-delete" :disabled="saving" :class="COMPACT_SECONDARY_BUTTON" @click="deleting = true">Delete</button>
          <button type="button" data-test="plan-copy" :disabled="saving" :class="COMPACT_SECONDARY_BUTTON" @click="copy(toForm(plan, limits))">Copy plan</button>
        </div>
      </div>

      <div class="px-4 flex flex-col gap-4 flex-1 min-h-0">
        <div v-if="error" data-test="plans-error" role="alert"
          class="p-3 rounded-sm bg-red-50 dark:bg-red-500/10 border border-red-200 dark:border-red-500/30 text-xs text-red-700 dark:text-red-300 break-words">{{ error }}</div>

        <LoadingState v-if="loading" class="py-8" :label="waiting ? SERVER_AWAY : undefined" />
        <div v-else-if="!answer"><button type="button" data-test="plans-retry" :class="SECONDARY_BUTTON" @click="load">Try again</button></div>

        <FreeEnding v-else-if="ending" :plan="plan" @close="open(plan.id)" @signed-out="signedOut" />
        <PlanForm v-else-if="plan" :key="`${shown} ${plan.id}`" :plan="plan" :start="plan.id ? null : copied" :plans="answer.plans" :limits="limits" :waiting="answer.lacks ? 0 : answer.waiting"
          @saved="saved" @stored="answer = $event" @saving="saving = $event" @copy="copy" @close="open()" @reload="reload" @signed-out="signedOut" />

        <CanceledList v-else-if="canceled" @signed-out="signedOut" />
        <LeadList v-else-if="followUp" @signed-out="signedOut" />

        <!-- The page itself does not scroll. -->
        <div v-else data-test="plans-list" class="flex-1 min-h-0 overflow-y-auto -mx-1 px-1 pb-1 space-y-4">
          <section v-if="answer.lacks" data-test="plans-lacks" :class="BOX" class="p-4 sm:px-8">
            <h2 class="text-sm/6 font-bold text-ink">Nobody can subscribe</h2>
            <p class="text-xs/5 text-quiet text-pretty">{{ answer.lacks }} Set it under Config and restart the server. Until then nobody needs a plan{{ answer.waiting ? `; ${onSale ? 'from then on' : 'once a plan is on sale too,'} ${plural(answer.waiting, 'organization')} without one can't work until ${answer.waiting === 1 ? 'it chooses' : 'they choose'} one` : '' }}.</p>
          </section>
          <section v-if="answer.undecided" data-test="plans-undecided" :class="BOX" class="p-4 sm:px-8 flex flex-col sm:flex-row sm:items-center gap-4">
            <div class="flex-1 min-w-0">
              <h2 class="text-sm/6 font-bold text-ink">{{ plural(answer.undecided, 'organization') }} without a decision</h2>
              <p class="text-xs/5 text-quiet text-pretty">{{ cameHow }} Everything works for {{ answer.undecided === 1 ? 'it' : 'them' }} until you decide.</p>
            </div>
            <div class="grid sm:flex gap-2 shrink-0 sm:max-w-1/2">
              <button type="button" data-test="plans-none" :disabled="busy" :class="SECONDARY_BUTTON" @click="deciding = 'none'">Give no plan</button>
              <button type="button" data-test="plans-free" :disabled="busy" :class="SECONDARY_BUTTON" @click="askFree">Give {{ given }}</button>
            </div>
          </section>

          <section :class="BOX" class="px-4 sm:px-8 py-3">
            <ul>
              <li v-for="p in answer.plans" :key="p.id">
                <button type="button" data-test="plan-row" :class="ROW" @click="open(p.id)">
                  <span class="min-w-0">
                    <span class="block text-sm/6 font-semibold text-ink break-words">{{ p.name }}</span>
                    <span v-if="p.description" class="block text-xs/5 text-quiet break-words">{{ p.description }}</span>
                    <span v-if="p.state === 'given' && answer.freeEndsAt" data-test="plan-ends" class="block text-xs/5 text-ink break-words">{{ freeEnds(answer) }}</span>
                    <span v-if="p.missing" data-test="plan-missing" class="block text-xs/5 text-ink break-words">Nobody can buy it: its prices are not in this Stripe account yet. Open it and save it.</span>
                  </span>
                  <span class="text-xs/5 text-quiet text-right md:text-left">{{ STATES[p.state] }}</span>
                  <span class="text-xs/5 text-ink tabular-nums">{{ prices(p) }}</span>
                  <span class="text-xs/5 text-quiet tabular-nums text-right">{{ p.organizations ? plural(p.organizations, 'organization') : 'Nobody yet' }}</span>
                </button>
              </li>
            </ul>
          </section>
          <section v-if="answer.followUp" :class="BOX" class="px-4 sm:px-8 py-1">
            <button type="button" data-test="plans-follow-up" class="w-full py-2 min-h-11 text-left flex items-center justify-between gap-6 outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25 rounded-sm" @click="router.push({ query: { followUp: 1 } })">
              <span class="text-sm/6 font-semibold text-ink">Follow up</span>
              <span class="text-xs/5 text-quiet text-right">Who has no subscription yet</span>
            </button>
          </section>
          <section v-if="answer.canceled" :class="BOX" class="px-4 sm:px-8 py-1">
            <button type="button" data-test="plans-canceled" class="w-full py-2 min-h-11 text-left flex items-center justify-between gap-6 outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25 rounded-sm" @click="router.push({ query: { canceled: 1 } })">
              <span class="text-sm/6 font-semibold text-ink">Cancelled</span>
              <span class="text-xs/5 text-quiet tabular-nums">{{ plural(answer.canceled, 'organization') }}</span>
            </button>
          </section>
          <p v-if="answer.unknownPrice" data-test="plans-unknown" class="text-xs/5 text-quiet text-pretty">{{ plural(answer.unknownPrice, 'organization') }} {{ answer.unknownPrice === 1 ? 'pays' : 'pay' }} a price that was set up in Stripe and is none of these plans. Everything goes on working there, and only Stripe can change it.</p>
        </div>
      </div>
    </div>

    <ModalShell :show="!!deciding" wide :danger="harsh" :title="`Give ${plural(answer?.undecided ?? 0, 'organization')} ${deciding === 'free' ? given : 'no plan'}?`" @close="deciding = ''">
      <div data-test="plans-decide">
        <template v-if="deciding === 'free'">
          <p>They go on working, with the limits of {{ given }}. What is over a limit stays, but nothing new can be added there.</p>
          <p v-if="freeDays" data-test="plans-free-deletes" class="mt-3">{{ deletesFrom(fromTomorrow(), freeDays) }}: {{ given }} keeps them for less time than these organizations have now. A deleted task cannot be brought back.</p>
        </template>
        <p v-else-if="selling">They can't work from now on until they choose a plan. {{ staysSays }} To give them time, give {{ given }} instead, and set a date for its end.</p>
        <p v-else-if="answer.lacks">They go on working until people can subscribe again, once the terms are complete{{ onSale ? '' : ' and a plan is on sale' }}. From then on they can't work until they choose a plan. {{ staysSays }}</p>
        <p v-else>They go on working until you put a plan on sale. From then on they can't work until they choose one. {{ staysSays }}</p>
        <p v-if="failed" role="alert" :class="ERROR" class="mt-3">{{ failed }}</p>
      </div>
      <template #footer>
        <button type="button" :class="CANCEL_BUTTON" @click="deciding = ''">Cancel</button>
        <button type="button" data-test="plans-decide-confirm" :disabled="busy" :class="harsh ? DANGER_BUTTON : PRIMARY_BUTTON" @click="give">Give {{ deciding === 'free' ? given : 'no plan' }}</button>
      </template>
    </ModalShell>

    <DeleteModal :show="deleting" title="Delete this plan?" confirm-label="Delete plan" @close="deleting = false" @confirm="act(() => deletePlan(plan.id, plan.revision), () => ['Plan deleted.', 'success'])">
      <p><span class="text-black dark:text-white font-semibold break-words">{{ plan?.name }}</span> goes from this page, and its prices are archived in Stripe. This cannot be undone.</p>
      <p v-if="failed" role="alert" :class="ERROR">{{ failed }}</p>
    </DeleteModal>
  </AdminLayout>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import AdminLayout from '../../../agentrq/frontend/src/components/AdminLayout.vue'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import LoadingState from '../../../agentrq/frontend/src/components/LoadingState.vue'
import ModalShell from '../../../agentrq/frontend/src/components/ModalShell.vue'
import PageActionButton from '../../../agentrq/frontend/src/components/PageActionButton.vue'
import { SERVER_AWAY, useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { CANCEL_BUTTON, COMPACT_SECONDARY_BUTTON, DANGER_BUTTON, ERROR, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { fetchDefaults } from '../../../limits/frontend/api'
import { decide, deletePlan, fetchPlans } from '../adminApi'
import CanceledList from '../components/CanceledList.vue'
import FreeEnding from '../components/FreeEnding.vue'
import LeadList from '../components/LeadList.vue'
import PlanForm from '../components/PlanForm.vue'
import { plural } from '../money'
import { copyOf, deletesFrom, freeEnds, freeKeeps, fromTomorrow, NEW, prices, STATES, toForm } from '../plans'

const BOX = 'bg-white dark:bg-zinc-900 border border-gray-100 dark:border-zinc-800 rounded-sm shadow-sm'
const ROW = 'w-full py-3 min-h-11 text-left grid items-center gap-x-6 gap-y-0.5 grid-cols-[minmax(0,1fr)_auto] md:grid-cols-[minmax(0,1fr)_7rem_12rem_9rem] outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25 rounded-sm'

const route = useRoute()
const router = useRouter()
const { addToast, notifyError } = useToasts()
const { read, waiting } = useServerWait()
// { plans, lacks, undecided, reopened, waiting, unknownPrice, canceled, freeEndsAt, freeEnding, freeEndsForAll, followUp }, null until they are read.
const answer = ref(null)
// The Limits add-on's answer, null while it is off.
const limits = ref(null)
const loading = ref(false)
const error = ref('')
// Counts what was read, and copied: a form begins anew with it.
const shown = ref(0)
// What a new plan starts with, when it is a copy.
const copied = ref(null)
const deciding = ref('')
const deleting = ref(false)
const failed = ref('')
const busy = ref(false)
// While the form saves its plan.
const saving = ref(false)

const plan = computed(() => {
  if (!answer.value || !route.query.plan) return null
  return route.query.plan === 'new' ? NEW : answer.value.plans.find((p) => String(p.id) === route.query.plan) ?? null
})
// Whether it is about the end of the Free plan.
const ending = computed(() => plan.value?.state === 'given' && !!route.query.ending)
// Whether it is about those whose subscription ended.
const canceled = computed(() => !plan.value && !!route.query.canceled)
// Whether it is about those without a subscription, where the admins follow up.
const followUp = computed(() => !plan.value && !canceled.value && !!route.query.followUp && !!answer.value?.followUp)
// Whether it is a list of organizations, not the plans.
const others = computed(() => canceled.value || followUp.value)
const title = computed(() => (followUp.value ? 'Follow up' : canceled.value ? 'Cancelled' : plan.value ? plan.value.name || 'New plan' : 'Plans'))
const about = computed(() => {
  const p = plan.value
  if (canceled.value) return 'Organizations whose subscription ended. They have no plan until they subscribe again.'
  if (followUp.value) return 'Organizations without a subscription, the latest first. Whoever subscribes leaves by themselves.'
  if (!p) return 'What organizations can subscribe to, and how much each plan gives them.'
  if (!p.id) return 'It is stored once you create it.'
  return `${STATES[p.state]}. ${p.organizations ? `${plural(p.organizations, 'organization')} on it` : 'Nobody is on it'}.`
})

// What the plan that an admin gives is called. It is there while anybody is to be decided on.
const given = computed(() => answer.value?.plans.find((p) => p.state === 'given')?.name)
// After how many days those that get Free lose tasks, 0 for no change.
const freeDays = computed(() => freeKeeps(limits.value, answer.value.plans, !!answer.value.reopened))

const onSale = computed(() => answer.value.plans.some((p) => p.state === 'onSale'))
const selling = computed(() => !answer.value.lacks && onSale.value)
// Whether the answer takes something from them at once.
const harsh = computed(() => (deciding.value === 'free' ? !!freeDays.value : !!deciding.value && selling.value))
// Why nobody has decided on them yet.
const cameHow = computed(() => {
  const one = answer.value.undecided === 1
  if (!answer.value.reopened) return `${one ? 'It was' : 'They were'} here before plans were turned on.`
  if (answer.value.reopened === answer.value.undecided) return `${one ? 'It' : 'They'} worked without a plan while plans were turned off.`
  return 'They came while plans were turned off, or worked without a plan then.'
})

const signedOut = () => router.replace('/admin/login')
const open = (id) => router.push({ query: id ? { plan: id } : {} })

function copy(form) {
  copied.value = copyOf(form)
  shown.value++
  open('new')
}

/** The Limits add-on's answer. Off, it has none: a plan has no limits then. */
const fetchLimits = () => fetchDefaults().catch((e) => {
  if (e.status !== 404) throw e
  return { off: true }
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    const plans = await read(() => fetchPlans())
    if (!plans) return signedOut()
    const own = await read(fetchLimits)
    if (!own) return signedOut()
    limits.value = own.off ? null : own
    answer.value = plans
    shown.value++
  } catch (e) {
    answer.value = null
    error.value = e.message
  } finally {
    loading.value = false
  }
}

// A new plan that is stored by now is read at its own address, not as a new one.
async function reload(id) {
  if (id) await router.replace({ query: { plan: id } })
  load()
}

async function saved(p) {
  addToast(plan.value.id ? 'Plan saved. It counts from now on.' : 'Draft created.', 'success')
  copied.value = null
  await router.replace({ query: { plan: p.id } })
  load()
}

const staysSays = computed(() => answer.value?.deletes ? 'Whoever created an organization can export its data. Where a subscription ended, that data is deleted 14 days after an email told their admins, or later.' : 'Their data stays, and whoever created an organization can export it.')

/** Asks whether those without a decision get Free. What it deletes is said by the limits of now: another admin may have changed them. */
async function askFree() {
  busy.value = true
  try {
    const own = await fetchLimits()
    if (!own) return signedOut()
    limits.value = own.off ? null : own
    // Not where they went on to a plan meanwhile.
    if (!route.query.plan) deciding.value = 'free'
  } catch {
    notifyError(`Nothing was changed: what ${given.value} deletes could not be read. Try again.`)
  } finally {
    busy.value = false
  }
}

function give() {
  const free = deciding.value === 'free', name = free ? given.value : 'no plan'
  // Another admin may have decided meanwhile: that stands.
  return act(() => decide(free, selling.value), ({ decided }) => (decided ? [`${plural(decided, 'organization')} given ${name}.`, 'success'] : ['Another admin has decided already. Nothing was changed.', 'info']))
}

/** Does what a dialog asked, and shows the plans as they are after it. */
async function act(does, says) {
  failed.value = ''
  busy.value = true
  try {
    const plans = await does()
    if (!plans) return signedOut()
    addToast(...says(plans))
    deciding.value = ''
    deleting.value = false
    answer.value = plans
    if (route.query.plan) open()
  } catch (e) {
    // What it does to them is another now, and is read again.
    const now = e.status === 409 && deciding.value && await fetchPlans().catch(() => null)
    if (now) answer.value = now
    if (now?.undecided === 0) deciding.value = ''
    // A question that was closed cannot say it.
    if (deciding.value || deleting.value) failed.value = e.message
    else notifyError(e.message)
  } finally {
    busy.value = false
  }
}

watch([deciding, deleting], () => { failed.value = '' })
// The list is read at each visit of it, as a plan may have been saved in between.
watch(() => [route.query.plan, route.query.canceled || route.query.followUp], ([id, list]) => {
  // What was asked was of the plan that is left.
  deciding.value = ''
  deleting.value = false
  if (id !== 'new') copied.value = null
  if (!id && !list) load()
}, { flush: 'post' })
load()
</script>
