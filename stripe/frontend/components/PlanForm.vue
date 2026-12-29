<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- One plan with its prices, agents and limits. A new one is stored only once
     it is saved. The plan is saved first, as Stripe may refuse it, and then its
     limits, which are the Limits add-on's. -->
<template>
  <SettingsPanel ref="panel" tabindex="-1" data-test="plan-form" title="Plan" :help="help" @submit="save()">
    <!-- What is typed while it is saved would be neither saved nor asked about. -->
    <fieldset :disabled="busy" class="contents">
      <SettingsCategory :title="sold ? 'Name and sale' : 'Name'">
        <SettingRow id="plan-name" label="Name" :error="errors.name"><template #default="f"><input :id="f.id" v-model="form.name" type="text" autocomplete="off" :aria-invalid="f.invalid || undefined" :aria-describedby="f.describedBy" :class="fieldClass(f.invalid)" class="max-w-sm" @input="edited('name')" /></template></SettingRow>
        <SettingRow id="plan-description" label="Description" help="Shown under the name on the Billing page." :error="errors.description"><template #default="f"><input :id="f.id" v-model="form.description" type="text" autocomplete="off" :aria-invalid="f.invalid || undefined" :aria-describedby="f.describedBy" :class="fieldClass(f.invalid)" class="max-w-xl" @input="edited('description')" /></template></SettingRow>
        <SettingRow v-if="sold && was.id" id="plan-state" label="Sale" :help="SALE_HELP" :error="errors.state">
          <template #default><SegmentedControl v-model="form.state" :options="sales" aria-label="Sale" @update:model-value="edited('state')" />
            <p v-if="closes" data-test="plan-closes" role="status" class="mt-1.5 text-xs/5 text-quiet">{{ plural(waiting, 'organization') }} without a plan can't work from then on until {{ waiting === 1 ? 'it chooses' : 'they choose' }} one.</p>
          </template>
        </SettingRow>
        <SettingRow v-if="sold" id="plan-trialDays" label="Trial" help="Once for each user, before the first payment." :error="errors.trialDays"><template #default="f"><NumberField :id="f.id" v-model="form.trialDays" unit="days" placeholder="None" :invalid="f.invalid" :described-by="f.describedBy" @input="edited('trialDays')" /></template></SettingRow>
        <SettingRow v-if="was.id" id="plan-position" label="Place" help="Plans with a lower number come first." :error="errors.position"><template #default="f"><NumberField :id="f.id" v-model="form.position" placeholder="First" :invalid="f.invalid" :described-by="f.describedBy" @input="edited('position')" /></template></SettingRow>
      </SettingsCategory>
      <SettingsCategory v-if="sold" title="Price per user" :help="`Without tax. ${priced('seat')}`.trim()">
        <SettingRow v-for="p in SEATS" :id="`plan-${p.field}`" :key="p.field" :label="p.label" :error="errors[p.field]"><template #default="f"><PriceField :id="f.id" v-model="form[p.field]" :each="p.each" :invalid="f.invalid" :described-by="f.describedBy" @input="edited(p.field)" /></template></SettingRow>
      </SettingsCategory>
      <SettingsCategory title="Active agent connections" :help="priced('agent')">
        <SettingRow id="plan-agentsIncluded" label="Included" help="Per user. Empty is the system default from the Limits page." :error="errors.agentsIncluded"><template #default="f"><NumberField :id="f.id" v-model="form.agentsIncluded" unit="connections" placeholder="Default" :invalid="f.invalid" :described-by="f.describedBy" @input="edited('agentsIncluded')" /></template></SettingRow>
        <template v-if="sold">
          <SettingRow v-for="p in AGENTS" :id="`plan-${p.field}`" :key="p.field" :label="p.label" :error="errors[p.field]"><template #default="f"><PriceField :id="f.id" v-model="form[p.field]" :each="p.each" :invalid="f.invalid" :described-by="f.describedBy" @input="edited(p.field)" /></template></SettingRow>
          <SettingRow id="plan-agentsMost" label="Most" help="With the additional ones, for each seat. The organization shares the additional ones." :error="errors.agentsMost"><template #default="f"><NumberField :id="f.id" v-model="form.agentsMost" unit="connections" placeholder="Included" :invalid="f.invalid" :described-by="f.describedBy" @input="edited('agentsMost')" /></template></SettingRow>
        </template>
      </SettingsCategory>
      <SettingsCategory title="Limits" :help="limits ? 'They count for each user of the organizations on this plan as soon as you save.' : 'The Limits add-on is off, so nothing is limited, whatever a plan says. Turn it on to give this plan limits.'">
        <SettingRow v-for="k in kinds" :id="`plan-limit-${k.key}`" :key="k.key" data-test="plan-limit-row" :label="k.label" :help="`${k.help} ${defaultSays(limits, k)}`" :error="errors[`limit-${k.key}`]">
          <template #default="f">
            <PlanLimitField :id="f.id" v-model:how="form.limits[k.key].how" v-model:number="form.limits[k.key].number" :limit="k" :invalid="f.invalid" :described-by="f.describedBy" @edited="edited(`limit-${k.key}`)" />
            <p v-if="keepsLess(form, k, limits, plans)" data-test="plan-keeps-less" role="status" class="mt-1.5 text-xs/5 text-quiet">{{ keepsLess(form, k, limits, plans) }}</p>
          </template>
        </SettingRow>
      </SettingsCategory>
    </fieldset>
    <template #actions>
      <p v-if="failed" data-test="plan-failed" role="alert" :class="[ERROR, ACTIONS_MESSAGE]">{{ failed }}</p>
      <WrongFields :fields="wrong" />
      <button v-if="stale" type="button" data-test="plan-reload" :class="SECONDARY_BUTTON" @click="emit('reload', was.id)">Reload</button>
      <button type="button" data-test="plan-cancel" :disabled="busy" :class="CANCEL_BUTTON" @click="emit('close')">Cancel</button>
      <button type="submit" data-test="plan-save" :disabled="busy || !differs" :class="PRIMARY_BUTTON">{{ was.id ? 'Save' : 'Create draft' }}</button>
    </template>
  </SettingsPanel>
  <PlanLowerDialog v-if="asking" v-bind="asking" :name="was.name" :copies="sold" @close="keep" @copy="emit('copy', form)" @confirm="save(true)" />
</template>

<script setup>
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import NumberField from '../../../agentrq/frontend/src/components/NumberField.vue'
import SegmentedControl from '../../../agentrq/frontend/src/components/SegmentedControl.vue'
import SettingRow from '../../../agentrq/frontend/src/components/SettingRow.vue'
import SettingsCategory from '../../../agentrq/frontend/src/components/SettingsCategory.vue'
import SettingsPanel from '../../../agentrq/frontend/src/components/SettingsPanel.vue'
import WrongFields from '../../../agentrq/frontend/src/components/WrongFields.vue'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { ACTIONS_MESSAGE } from '../../../agentrq/frontend/src/utils/adminRegions'
import { CANCEL_BUTTON, ERROR, fieldClass, PRIMARY_BUTTON, SECONDARY_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles'
import { goToField } from '../../../agentrq/frontend/src/utils/forms'
import { planImpact, previewPlan, savePlanLimits } from '../../../limits/frontend/api'
import { createPlan, savePlan } from '../adminApi'
import { plural } from '../money'
import { defaultSays, fromForm, keepsLess, kindsOf, limitChanges, lowered, newPrice, planChanged, STATES, toForm } from '../plans'
import PlanLimitField from './PlanLimitField.vue'
import PlanLowerDialog from './PlanLowerDialog.vue'
import PriceField from './PriceField.vue'

const props = defineProps({
  // The plan as it is stored, or NEW.
  plan: { type: Object, required: true },
  // What the form starts with, where that is not the plan: a copy.
  start: { type: Object, default: null },
  plans: { type: Array, required: true },
  // The Limits add-on's answer, null while it is off.
  limits: { type: Object, default: null },
  // How many have no plan, and stop working with the first one on sale.
  waiting: { type: Number, default: 0 },
})
// saving is whether a save runs: the page's own buttons wait too. stored hands
// on the plans as a save left them, also where the limits fail after it.
const emit = defineEmits(['saved', 'stored', 'saving', 'copy', 'close', 'reload', 'signedOut'])

const SEATS = [{ field: 'seatMonth', label: 'By the month', each: 'a month' }, { field: 'seatYear', label: 'By the year', each: 'a year' }]
const AGENTS = [{ field: 'agentMonth', label: 'Additional agent connection, by the month', each: 'a month' }, { field: 'agentYear', label: 'Additional agent connection, by the year', each: 'a year' }]
const SALE_HELP = 'On sale, it is made in Stripe and shown on the Billing page. Taken off sale, nobody new gets it, and who has it keeps it.'

const kinds = kindsOf(props.limits)
// As it is stored: a new one from its first save on, also when its limits
// could not be saved.
const was = ref(props.plan)
const wasForm = ref(toForm(props.plan, props.limits))
const form = reactive(props.start ?? toForm(props.plan, props.limits))
const { addToast, notifyError } = useToasts()
// Not a model: one is as it was until the page is drawn, and a second press would save again.
const busy = ref(false)
watch(busy, (is) => emit('saving', is), { flush: 'sync' })
const errors = ref({})
const failed = ref('')
const stale = ref(false)
// What the dialog says while a lower number is asked about.
const asking = ref(null)
const panel = ref(null)

const sold = computed(() => was.value.state !== 'given')
const help = computed(() => {
  if (!sold.value) return 'Only an admin gives this plan. It has no price and is never on sale.'
  if (!was.value.id) return 'Nobody sees a draft. You put it on sale once it is as you want it.'
  return was.value.missing ? 'Its prices are not in this Stripe account yet, so nobody can buy it. Save it to make them.' : 'AgentRQ keeps the plan, and makes its product and prices in Stripe when it is on sale.'
})
// One that was on sale is never a draft again.
const sales = computed(() => (was.value.state === 'draft' ? ['draft', 'onSale'] : ['onSale', 'offSale']).map((s) => ({ value: s, label: STATES[s] })))
const read = computed(() => fromForm(form, kinds))
// Read back as a form is, so that opening a plan changes nothing of it.
const stored = computed(() => fromForm(wasForm.value, kinds).plan)
const changed = () => !was.value.id || was.value.missing || planChanged(read.value.plan, stored.value)
const priced = (item) => newPrice(read.value.plan, was.value, item)
// How many stop working with it once it is on sale.
const closes = computed(() => (form.state === 'onSale' ? props.waiting : 0))
const differs = computed(() => changed() || Object.keys(read.value.errors).length > 0 || limitChanges(form, wasForm.value, kinds).length > 0)

const LABELS = { name: 'Name', description: 'Description', state: 'Sale', trialDays: 'Trial', position: 'Place', agentsIncluded: 'Included', agentsMost: 'Most', ...Object.fromEntries([...SEATS, ...AGENTS].map((p) => [p.field, p.label])), ...Object.fromEntries(kinds.map((k) => [`limit-${k.key}`, k.label])) }
const fieldId = (f) => `plan-${f}`
const wrong = computed(() => Object.keys(errors.value).map((f) => ({ id: fieldId(f), label: LABELS[f] })))

function edited(field) {
  delete errors.value[field]
}

/** What had the focus was disabled, or is gone. */
async function focusPanel() {
  await nextTick()
  panel.value.$el.focus({ preventScroll: true })
}

function keep() {
  asking.value = null
  return focusPanel()
}

async function refuse(at) {
  errors.value = at
  await nextTick()
  goToField(fieldId(Object.keys(at)[0]))
}

/** What has to be asked before plan and changes are saved: null for nothing.
 *  Whether anybody is on the plan is asked too, as somebody may have come to it
 *  since the page was opened. */
async function question(plan, changes) {
  if (!was.value.id || !props.limits) return null
  const less = lowered(form, wasForm.value, plan, was.value, props.limits)
  const days = changes.filter((c) => c.value !== 'unlimited' && kinds.find((k) => k.key === c.kind).deletes)
  if (!less.length && !days.length) return null
  const impact = await planImpact(was.value.id, Object.fromEntries(less.map((l) => [l.key, l.value])))
  if (!impact) return signedOut()
  if (!impact.organizations && impact.all) return null
  const deletes = []
  for (const { kind, value } of days) {
    const answer = await previewPlan(was.value.id, kind, value)
    if (!answer) return signedOut()
    // With the days it counted: the system default may be another than this
    // page has read.
    if (answer.shorter) deletes.push({ ...answer, key: kind })
  }
  return less.length || deletes.length ? { less, deletes, ...impact } : null
}

const ENDED = Symbol('ended')
function signedOut() {
  emit('signedOut')
  return ENDED
}

async function save(meant = false) {
  if (busy.value) return
  const { plan, errors: bad } = read.value
  failed.value = ''
  stale.value = false
  asking.value = null
  if (Object.keys(bad).length) return refuse(bad)
  const changes = limitChanges(form, wasForm.value, kinds)
  errors.value = {}
  busy.value = true
  try {
    const ask = meant ? null : await question(plan, changes).catch(() => {
      throw new Error('Nothing was saved: whom it concerns could not be counted. Try again.')
    })
    if (ask === ENDED) return
    if (ask && left) throw new Error('Nothing was saved, as the page was left before you confirmed the lower limits.')
    if (ask) asking.value = ask
    else await store(plan, changes)
  } catch (e) {
    if (left) return notifyError(`${plan.name}: ${e.message}`)
    // Before a field can take the focus.
    busy.value = false
    if (e.field && LABELS[e.field]) return refuse({ [e.field]: e.message })
    failed.value = e.message
    stale.value = e.status === 409
    await focusPanel()
  } finally {
    busy.value = false
  }
}

async function store(plan, changes) {
  const sent = changed()
  if (sent) {
    const answer = await (was.value.id ? savePlan({ ...plan, warned: closes.value }) : createPlan(plan))
    if (!answer) return signedOut()
    // A new one is known by its name, which no other has.
    const now = answer.plans.find((p) => (plan.id ? p.id === plan.id : p.name === plan.name))
    if (!now) {
      // Free, whose last organization left it meanwhile: it has no limits to
      // set any more either.
      addToast(`${plan.name} is saved${changes.length ? ', but not its limits' : ''}. Nobody has it any more, so it is not listed.`, changes.length ? 'info' : 'success')
      return left || emit('close')
    }
    was.value = now
    wasForm.value = { ...toForm(was.value, props.limits), limits: wasForm.value.limits }
    Object.assign(form, { id: was.value.id, revision: was.value.revision, position: String(was.value.position || ''), state: was.value.state })
    emit('stored', answer)
  }
  if (changes.length) {
    try {
      if (!await savePlanLimits(was.value.id, changes)) return signedOut()
    } catch (e) {
      // The server's words for a refusal of its own; "nothing was saved" would
      // not be true of the plan.
      const why = e.status === 409 ? 'Someone else changed them: reload to see them.' : e.status < 500 ? e.message : 'The server could not confirm it. Reload to see what is stored.'
      throw Object.assign(new Error(`${sent ? 'The plan is saved, but not its limits.' : 'Its limits were not saved.'} ${why}`), { status: e.status })
    }
  }
  if (left) addToast(`${plan.name} is saved.`, 'success')
  else emit('saved', was.value)
}

// Once the page is left, only a toast can say what became of a save.
let left = false
onBeforeUnmount(() => {
  left = true
  busy.value = false
})
</script>
