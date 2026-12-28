<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The people of an organization, and who is invited to it. Its admins invite,
     change roles and remove; a member reads the list and can leave. While
     nobody can be invited and nobody else is in, it is a list to read. -->
<template>
  <section ref="section" data-test="organization-people" tabindex="-1" class="pt-6 border-t border-gray-100 dark:border-zinc-800/50 space-y-3 outline-none" aria-labelledby="organization-people">
    <div class="flex items-baseline justify-between gap-3">
      <h2 id="organization-people" class="text-[10px] font-bold text-gray-400 dark:text-zinc-500 uppercase tracking-widest">People</h2>
      <p v-if="counted" data-test="organization-places" :class="HELP">{{ taken }}</p>
    </div>

    <p v-if="organization.pausedWork" data-test="organization-paused" class="text-xs text-gray-700 dark:text-zinc-300">
      {{ pausedSaid }}
      <router-link data-test="organization-paused-link" :class="PAGE_LINK" :to="organization.pausedWorkUrl">See and start {{ organization.pausedWork === 1 ? 'it' : 'them' }}</router-link>
    </p>
    <!-- With nothing paused, the page still lists what somebody who left can reach. -->
    <p v-else-if="leftBehind" data-test="organization-left" class="text-xs text-gray-700 dark:text-zinc-300">
      <router-link data-test="organization-left-link" :class="PAGE_LINK" to="/tasks/paused">See what people who left can still reach</router-link>
    </p>

    <template v-if="admin && organization.invitePeople">
      <div v-if="waitsForOrder && !closedAccount && !organization.seatsUnknown" data-test="organization-ordered" class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <p class="text-xs text-gray-700 dark:text-zinc-300">{{ waitsForOrder }}</p>
        <router-link :to="organization.plansUrl" data-test="organization-order" :class="SECONDARY_BUTTON">Billing</router-link>
      </div>
      <div v-if="closedAccount" data-test="organization-no-plan" class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <p class="text-xs text-gray-700 dark:text-zinc-300">You need a running plan to invite people.</p>
        <router-link :to="closedAccount.pages[0]" data-test="organization-choose-plan" :class="SECONDARY_BUTTON">Billing</router-link>
      </div>
      <div v-else-if="organization.seatsUnknown" data-test="organization-seats-unknown" class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <p class="text-xs text-gray-700 dark:text-zinc-300">How many seats there are is not known right now, so nobody new can join. Whoever is in stays.</p>
        <router-link :to="organization.plansUrl" data-test="organization-look" :class="SECONDARY_BUTTON">Billing</router-link>
      </div>
      <div v-else-if="full" data-test="organization-full" class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3">
        <p class="text-xs text-gray-700 dark:text-zinc-300">{{ allTaken }}</p>
        <router-link :to="organization.plansUrl" data-test="organization-add-places" :class="SECONDARY_BUTTON">Add seats</router-link>
      </div>
      <!-- One column on a phone. From sm the address, the role and the button are
           a row, and what else there is comes under it. -->
      <form v-else data-test="invite-form" class="flex flex-col gap-2 sm:grid sm:grid-cols-[minmax(0,1fr)_auto_auto]" @submit.prevent="invite">
        <label :class="[LABEL, 'sm:col-span-3']" for="invite-email">Invite by email</label>
        <p id="invite-reach" data-test="invite-reach" :class="[HELP, 'sm:col-span-3']">People you invite can give work to {{ whose }} agents and open their terminals. They can reach what {{ owner ? 'those' : 'your' }} agents can reach on {{ whose }} machines.</p>
        <input id="invite-email" v-model="email" data-test="invite-email" type="email" required autocomplete="off" placeholder="name@company.com" @input="refused = ''"
               :aria-describedby="refused && !misnamed ? 'invite-reach invite-error' : 'invite-reach'" :class="['min-w-0', fieldClass(!!refused && !misnamed, { size: 'compact' })]" />
        <select v-model="role" data-test="invite-role" aria-label="Role of who you invite" :class="[fieldClass(false, { size: 'compact' }), 'sm:!w-28']">
          <option value="member">Member</option>
          <option value="admin">Admin</option>
        </select>
        <div v-if="naming" class="flex flex-col gap-2 pt-1 sm:col-span-3 sm:order-last">
          <label :class="LABEL" for="invite-name">Name your organization</label>
          <input id="invite-name" v-model="newName" data-test="invite-name" type="text" required maxlength="60" autocomplete="off" @input="refused = ''"
                 :aria-describedby="misnamed && refused ? 'invite-name-help invite-error' : 'invite-name-help'" :class="fieldClass(misnamed && !!refused, { size: 'compact' })" />
          <p id="invite-name-help" :class="HELP">Who you invite sees this name.</p>
        </div>
        <button type="submit" :disabled="busy" :class="PRIMARY_BUTTON">Invite</button>
        <p v-if="refused" id="invite-error" data-test="invite-error" role="alert" :class="[ERROR, 'sm:col-span-3 sm:order-last']">{{ refused }}</p>
      </form>
    </template>
    <p v-else-if="full" data-test="organization-full" class="text-xs text-gray-700 dark:text-zinc-300">{{ allTaken }} To add more, ask an admin: {{ admins }}.</p>

    <div v-if="link" class="space-y-2">
      <p data-test="invite-link-text" class="text-xs text-gray-700 dark:text-zinc-300">No email was sent. Share this link with <span class="font-semibold break-words">{{ link.email }}</span>. It works once, for that address.</p>
      <div class="flex gap-2">
        <CopyField class="min-w-0 flex-1" :value="link.url" label="Invitation link" copy-label="Copy link" input-test="invite-link" button-test="invite-copy" />
        <button type="button" data-test="invite-link-done" :class="SECONDARY_BUTTON" @click="link = null">Done</button>
      </div>
    </div>

    <p v-if="problem || unread" data-test="organization-problem" role="alert" :class="ERROR">{{ problem || 'The open invitations could not be loaded.' }}</p>

    <!-- A team's members list, row for row. -->
    <ul class="divide-y divide-gray-100 dark:divide-zinc-800">
      <li v-for="m in organization.members" :key="m.userId" data-test="organization-member" class="group py-2.5 flex items-center gap-3">
        <div class="flex-1 min-w-0 flex items-center gap-3">
          <OwnerAvatar :owner="m" size="md" />
          <div class="flex-1 min-w-0">
            <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate" :title="personName(m)">{{ personName(m) }}<span v-if="m.userId === me" class="ml-1 text-[11px] font-medium text-gray-400">(you)</span></p>
            <p v-if="m.name" class="text-[11px] text-gray-500 dark:text-zinc-400 truncate" :title="m.email">{{ m.email }}</p>
            <!-- A phone has no room for it as a column of its own. -->
            <p v-if="manage && m.joinedAt" class="sm:hidden text-[11px] text-gray-500 dark:text-zinc-400">Since {{ dayOf(m.joinedAt) }}</p>
          </div>
        </div>
        <div :class="manage ? 'flex flex-col sm:flex-row items-end sm:items-center gap-1 sm:gap-3 shrink-0' : 'contents'">
          <span v-if="manage" data-test="member-since" class="hidden sm:block sm:w-32 text-[11px] text-gray-500 dark:text-zinc-400">{{ m.joinedAt ? `Since ${dayOf(m.joinedAt)}` : '' }}</span>
          <select v-if="admin && m.userId !== account" data-test="member-role" :value="m.role" :disabled="busy" :aria-label="`Role of ${personName(m)}`"
                  :class="[fieldClass(false, { size: 'compact' }), '!w-28 shrink-0']" @change="pick(m, $event.target)">
            <option value="member">Member</option>
            <option value="admin">Admin</option>
          </select>
          <span v-else data-test="organization-role" :class="['shrink-0 text-[11px] font-medium text-gray-500 dark:text-zinc-400', manage ? 'sm:w-28 sm:px-3' : 'w-16 text-right']">{{ named(m.role) }}</span>
          <div v-if="manage" class="empty:hidden sm:empty:flex sm:w-14 shrink-0 flex justify-end">
            <button v-if="m.userId === me && m.userId !== account" type="button" data-test="member-leave" :disabled="busy" :class="ROW_ACTION" @click="ask('leave', m)">Leave</button>
            <button v-else-if="admin && m.userId !== account" type="button" data-test="member-remove" :disabled="busy" :aria-label="`Remove ${personName(m)}`"
                    :class="[ROW_ACTION, DANGER_TEXT, QUIET]" @click="ask('remove', m)">Remove</button>
          </div>
        </div>
      </li>
    </ul>
    <p v-if="founder && organization.members.length > 1 && me" data-test="organization-founder" :class="HELP">{{ founderStays }}</p>

    <div v-if="invitations.length" class="pt-3 space-y-1">
      <h3 class="text-[10px] font-bold text-gray-400 dark:text-zinc-500 uppercase tracking-widest">Invited</h3>
      <ul class="divide-y divide-gray-100 dark:divide-zinc-800">
        <li v-for="i in invitations" :key="i.id" data-test="invitation" class="py-2.5 flex flex-col sm:flex-row sm:items-center gap-2">
          <div class="flex-1 min-w-0">
            <p class="text-sm font-bold text-gray-900 dark:text-zinc-100 truncate" :title="i.email">{{ i.email }}</p>
            <p class="text-[11px] text-gray-500 dark:text-zinc-400">{{ named(i.role) }} · {{ expiresIn(i.expiresAt) }}</p>
          </div>
          <div class="flex gap-4 shrink-0">
            <button v-if="!closedAccount" type="button" data-test="invitation-send" :disabled="busy" :aria-label="`Send the invitation to ${i.email} again`" :class="ROW_ACTION" @click="sendAgain(i)">Send again</button>
            <button type="button" data-test="invitation-take-back" :disabled="busy" :aria-label="`Take back the invitation to ${i.email}`" :class="[ROW_ACTION, DANGER_TEXT]" @click="takeBack(i)">Take back</button>
          </div>
        </li>
      </ul>
    </div>

    <Teleport to="body">
      <DeleteModal ref="modal" :show="!!asking" :title="question.title" :message="question.message" :confirm-label="question.confirm" @close="close" @confirm="confirmed">
        <template v-if="asking?.machines?.length" #default>
          <p>{{ question.message }}</p>
          <RemovalMachines v-model:ask="askFirst" :machines="asking.machines" :owner="owner" />
          <p v-if="question.after" data-test="removal-paused" class="mt-3">{{ question.after }}</p>
        </template>
        <template v-if="question.icon" #icon>
          <svg data-test="question-icon" class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" :d="question.icon" /></svg>
        </template>
      </DeleteModal>
    </Teleport>
  </section>
</template>

<script setup>
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { fetchMachines, fetchPausedWork } from '../../../agentrq/frontend/src/api'
import CopyField from '../../../agentrq/frontend/src/components/CopyField.vue'
import DeleteModal from '../../../agentrq/frontend/src/components/DeleteModal.vue'
import OwnerAvatar from '../../../agentrq/frontend/src/components/OwnerAvatar.vue'
import { useToasts } from '../../../agentrq/frontend/src/composables/useToasts'
import { ERROR, HELP, LABEL, PRIMARY_BUTTON, SECONDARY_BUTTON, fieldClass } from '../../../agentrq/frontend/src/utils/formStyles'
import { closedAccount } from '../../../agentrq/frontend/src/utils/closedAccount'
import { goToAccount } from '../account'
import { fetchOrganization, fetchWaiting, inviteMember, removeMember, renameOrganization, sendInvitationAgain, setMemberRole, takeBackInvitation } from '../api'
import { dayOf, expiresIn, named, orderSays, personName, sentence, waitSays } from '../words'
import RemovalMachines from './RemovalMachines.vue'

const props = defineProps({
  organization: { type: Object, required: true },
  invitations: { type: Array, default: () => [] },
  // Whether there may be invitations that could not be read.
  unread: { type: Boolean, default: false },
  // The person, and the account the organization is worked on as.
  me: { type: String, default: '' },
  account: { type: String, default: '' },
  // Reads the organization and its invitations again, without a spinner.
  refresh: { type: Function, required: true },
})

const ROW_ACTION = 'text-[10px] font-bold uppercase tracking-widest text-gray-700 dark:text-zinc-200 hover:underline disabled:opacity-40 pointer-coarse:min-h-11 outline-none focus-visible:ring-2 focus-visible:ring-gray-900/20 dark:focus-visible:ring-white/25'
const PAGE_LINK = 'font-bold underline underline-offset-2 text-gray-900 dark:text-zinc-100'
const DANGER_TEXT = '!text-red-600 dark:!text-red-400'
// Out of the way until the row is pointed at or has the focus; a finger can't point.
const QUIET = 'opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 pointer-coarse:opacity-100'

const manage = computed(() => props.organization.invitePeople || props.organization.members.length > 1)
const myRole = computed(() => props.organization.members.find((m) => m.userId === props.me)?.role)
const admin = computed(() => manage.value && myRole.value === 'admin')
const founder = computed(() => manage.value && props.organization.members.find((m) => m.userId === props.account))
const counted = computed(() => props.organization.invitePeople && props.organization.seats > 0 && !props.organization.seatsUnknown)
const full = computed(() => counted.value && props.organization.people >= props.organization.seats)
// A plan may get fewer seats than are in already.
const over = computed(() => full.value && props.organization.people > props.organization.seats)
const seats = computed(() => (props.organization.seats === 1 ? 'seat' : 'seats'))
const taken = computed(() => (over.value
  ? `${props.organization.people} in or invited, ${props.organization.seats} ${seats.value}`
  : `${props.organization.people} of ${props.organization.seats} ${seats.value} taken`))
const allTaken = computed(() => {
  // Counted by the server at one moment, and not by the list, read before it.
  const { people, invited, seats: there } = props.organization
  const waits = waitSays({ people: people - invited, invited, seats: there })
  if (waits) return waits
  if (over.value) return 'There are more people than seats.'
  if (props.organization.seats === 1) return 'The only seat is taken.'
  return `All ${props.organization.seats} seats are taken${props.organization.invited ? ', open invitations included' : ''}.`
})
const waitsForOrder = computed(() => {
  const { people, invited, ordered } = props.organization
  return orderSays({ people: people - invited, invited, ordered })
})
const admins = computed(() => props.organization.members.filter((m) => m.role === 'admin').map(personName).join(', '))
const founderStays = computed(() => (props.account === props.me
  ? 'This account is yours, so you stay its admin and cannot leave it or be removed.'
  : `The account is ${personName(founder.value)}’s, who stays its admin and cannot leave it or be removed.`))

const pausedSaid = computed(() => (props.organization.pausedWork === 1
  ? 'One schedule, task or trigger of somebody who left is paused.'
  : `${props.organization.pausedWork} schedules, tasks and triggers of people who left are paused.`))

// Whether somebody has left the account, which its admins alone are told. Read
// again with the organization, as after a removal.
const leftBehind = ref(false)
watch(() => props.organization, async () => {
  if (myRole.value !== 'admin') return
  try {
    leftBehind.value = (await fetchPausedWork()).leftUserIds.length > 0
  } catch {
    // The page says the rest; the link is back at the next read.
  }
}, { immediate: true })

const busy = ref(false)
const problem = ref('')
// The link of an invitation no email carried, with whose it is.
const link = ref(null)
const { notifySuccess } = useToasts()

// One change at a time, then the page reads what there is now, also after a
// refusal: somebody else may have changed it. Not after having left: what was
// left would only refuse.
async function change(call, { failed = (err) => { problem.value = sentence(err.message) }, leaves = false } = {}) {
  busy.value = true
  problem.value = ''
  let done = true
  try {
    await call()
  } catch (err) {
    done = false
    failed(err)
  }
  if (!done || !leaves) await props.refresh().catch(() => { problem.value = 'The page could not be refreshed. Reload it to see the latest.' })
  busy.value = false
  return done
}

const email = ref('')
const role = ref('member')
const refused = ref('')
// Whether it is the name that was refused.
const misnamed = ref(false)

// Nobody is invited to one still called Personal: asked for where they invite,
// once there is an address. Alone and inviting nobody, one is never asked.
const naming = computed(() => props.organization.unnamed && email.value.trim() !== '')
const typed = ref(null)
const newName = computed({
  get() {
    const first = founder.value?.name?.trim().split(/\s+/)[0]
    const suggested = first ? `${first}’s organization` : ''
    // None where the server would refuse it: too long, a web address, hidden
    // characters or our own name.
    return typed.value ?? (suggested.length > 60 || /\p{Cf}|agentrq|\.\p{L}{2}/iu.test(suggested) ? '' : suggested)
  },
  set: (name) => { typed.value = name },
})

function sent(to, answer, said) {
  link.value = answer.link ? { id: answer.invitation.id, email: to, url: answer.link } : null
  if (!answer.link) notifySuccess(said)
}

async function invite() {
  refused.value = ''
  const to = email.value.trim()
  const done = await change(async () => {
    // Read again: one named elsewhere since keeps that name.
    if (props.organization.unnamed && (await fetchOrganization()).unnamed) await renameOrganization(newName.value.trim())
    sent(to, await inviteMember(to, role.value), `${to} is invited`)
  }, { failed: (err) => { refused.value = sentence(err.message); misnamed.value = err.reason === 'name' } })
  if (done) email.value = ''
  // What was read since may have no form to say it in.
  else if (!admin.value || !props.organization.invitePeople) problem.value = `Not invited: ${to}. ${refused.value}`
}

// Said at the top of the list, so it names whom it was not sent to.
const sendAgain = (i) => change(async () => sent(i.email, await sendInvitationAgain(i.id), `Sent again to ${i.email}`),
  { failed: (err) => { problem.value = `Not sent to ${i.email}. ${sentence(err.message)}` } })
const takeBack = (i) => change(async () => {
  await takeBackInvitation(i.id)
  // Its link is of no use now.
  if (link.value?.id === i.id) link.value = null
})

// What is asked before it is done: `{ kind, member, machines, waiting }`.
const asking = ref(null)
const modal = useTemplateRef('modal')
const section = useTemplateRef('section')
let opener = null
let asks = 0

// What they saw on a machine they keep: only its owner can change that.
const keys = () => ` They could reach ${whose.value} machines through the agents: change the passwords and keys stored there.`
// Unread is null: there may be some, and the sentence still holds.
const readMachines = () => fetchMachines().then(({ machines }) => machines, () => null)
const unlisted = () => ` The machines could not be listed here, so each one waits until ${owner.value ? `${owner.value} confirms` : 'you confirm'} it on its page under Machines. To let them renew by themselves, press Cancel and try again.`
// How many of their schedules and waiting tasks it pauses. Unread is null: there
// may be some.
const readWaiting = (userId) => fetchWaiting(userId).catch(() => null)
const pauses = (n, whose) => {
  if (n === 0) return ''
  if (n === null) return ` Any schedules and waiting tasks of ${whose} are paused until an admin starts them again.`
  return n === 1
    ? ` One schedule or waiting task of ${whose} is paused until an admin starts it again.`
    : ` ${n} schedules and waiting tasks of ${whose} are paused until an admin starts them again.`
}
// The machines to be asked about, by id, and who confirms one, if not the reader.
const askFirst = ref([])
const owner = computed(() => (props.account === props.me || !founder.value ? '' : personName(founder.value)))
const whose = computed(() => (owner.value ? `${owner.value}’s` : 'your'))

// The profile menu's Log out arrow, and a person with a minus.
const LEAVE_ICON = 'M15.75 9V5.25A2.25 2.25 0 0013.5 3h-6a2.25 2.25 0 00-2.25 2.25v13.5A2.25 2.25 0 007.5 21h6a2.25 2.25 0 002.25-2.25V15m3 0l3-3m0 0l-3-3m3 3H9'
const DEMOTE_ICON = 'M22 10.5h-6m-2.25-4.125a3.375 3.375 0 11-6.75 0 3.375 3.375 0 016.75 0zM4 19.235v-.11a6.375 6.375 0 0112.75 0v.109A12.318 12.318 0 0110.374 21c-2.331 0-4.512-.645-6.374-1.766z'
const QUESTIONS = {
  remove: (m, { machines, waiting }) => ({ title: `Remove ${personName(m)}?`, confirm: 'Remove', message: `Their access ends within seconds. What they made here stays, and public links they created keep working.${machines?.length === 0 ? '' : keys()}${machines ? '' : unlisted()}${machines?.length ? '' : pauses(waiting, 'theirs')}`, after: machines?.length ? pauses(waiting, 'theirs').trim() : '' }),
  leave: (m, { waiting }) => ({ icon: LEAVE_ICON, title: 'Leave this organization?', confirm: 'Leave', message: `Your access ends within seconds. What you made here stays, and public links you created keep working.${pauses(waiting, 'yours')}` }),
  demote: () => ({ icon: DEMOTE_ICON, title: 'Stop being an admin?', confirm: 'Become a member', message: 'You will no longer invite, remove or change anybody.' }),
}
const question = computed(() => (asking.value ? QUESTIONS[asking.value.kind](asking.value.member, asking.value) : { title: '', confirm: '', message: '' }))

async function ask(kind, member, from = document.activeElement) {
  opener = from
  const nth = ++asks
  // Read before the question is put, so its words do not change under it.
  const [machines, waiting] = await Promise.all([
    kind === 'remove' ? readMachines() : [],
    kind === 'demote' ? 0 : readWaiting(member.userId),
  ])
  // Something else was pressed meanwhile: its question is the one to put.
  if (nth !== asks) return
  asking.value = { kind, member, machines, waiting }
  askFirst.value = []
  await nextTick()
  modal.value.focus()
}

// The keyboard goes back to what asked, or to the list when that is gone.
async function close() {
  asking.value = null
  await nextTick()
  if (opener?.isConnected) opener.focus()
  else section.value.focus()
}

async function confirmed() {
  const { kind, member, machines } = asking.value
  // Only a connection shown here renews by itself: a machine that comes later,
  // or connects again, waits.
  const renew = (machines ?? []).filter((m) => !m.willNeedConfirmation && !askFirst.value.includes(m.id)).map(({ id, connectedSince }) => ({ id, connectedSince }))
  asking.value = null
  if (kind === 'demote') await change(() => setMemberRole(member.userId, 'member'))
  else if (await change(() => removeMember(member.userId, renew), { leaves: kind === 'leave' }) && kind === 'leave') return goToAccount('')
  await close()
}

// A role counts as soon as it is picked; one's own, to a smaller one, is asked about.
async function pick(member, select) {
  const to = select.value
  if (member.userId === props.me && to === 'member') {
    select.value = member.role
    await ask('demote', member, select)
    return
  }
  if (!await change(() => setMemberRole(member.userId, to))) select.value = props.organization.members.find((m) => m.userId === member.userId)?.role ?? member.role
}
</script>
