<!--
  Copyright 2026 Contextual, Inc. https://agentrq.com
  This notice may not be modified or removed.
  SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
-->

<!-- The sidebar in team mode: the team's pages, then its workspaces.
     Members' shared workspaces of the same name are one team workspace, with
     each member's current task under it. The same rows as the Me sidebar, so
     the two read as one app. -->
<template>
  <div class="space-y-0.5" data-test="team-sidebar">
    <div v-if="expanded" class="p-2">
      <span class="text-[11px] font-medium text-gray-500 dark:text-zinc-400">Team</span>
    </div>

    <router-link v-for="item in shownItems" :key="item.label" :to="link(item.to)"
                 @mouseenter="showTooltip($event, item.label)" @mouseleave="hideTooltip"
                 class="items-center gap-2.5 px-2 py-1.5 text-xs transition-all duration-150 rounded-md"
                 :class="['flex', expanded ? '' : 'justify-center', rowClass(item.active())]">
      <svg class="w-4 h-4 shrink-0" fill="none" :viewBox="item.grid ? `0 0 ${item.grid} ${item.grid}` : '0 0 24 24'" stroke="currentColor" :stroke-width="item.grid ? 1 : 1.5">
        <path :transform="item.transform" stroke-linecap="round" stroke-linejoin="round" :d="item.icon" />
      </svg>
      <span v-if="expanded">{{ item.label }}</span>
    </router-link>

    <template v-if="expanded">
      <div class="p-2">
        <span class="text-[11px] font-medium text-gray-500 dark:text-zinc-400">Workspaces</span>
      </div>
      <p v-if="loaded && workspaces.length === 0" data-test="team-sidebar-empty" class="px-2 py-1 text-[11px] text-gray-400 dark:text-zinc-500">
        Nothing shared yet.
      </p>
      <div v-for="g in workspaces" :key="g.name" class="pb-1" data-test="team-group">
        <SidebarWorkspaceRow :to="link({ path: tasksPage, query: { workspace: g.name } })" data-test="team-workspace" :name="g.name"
                             :open="(route.query.workspace === g.name && !route.params.taskId) || settingsOf(g)"
                             :working="workingIn(g)" :of="g.workspaceIds.length" :rows="currentIn(g).length ? 'tasks' : ''" :folded="isFolded(foldKey(g))" @fold="toggleFold(foldKey(g))"
                             @mouseenter="showTooltip($event, g.name)" @mouseleave="hideTooltip">
          <template #icon>
            <svg class="size-3 text-gray-400 dark:text-zinc-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path stroke-linecap="round" stroke-linejoin="round" :d="WORKSPACE_ICON" /></svg>
          </template>
          <template #end>
            <span class="flex -space-x-1 shrink-0">
              <OwnerAvatar v-for="o in g.owners.slice(0, 3)" :key="o.userId ?? o.id" :owner="o" />
              <span v-if="g.owners.length > 3" class="text-[9px] text-gray-400 dark:text-zinc-500 pl-1.5">+{{ g.owners.length - 3 }}</span>
            </span>
          </template>
          <!-- Its settings, where a Me workspace has its actions. -->
          <template v-if="g.teamWorkspaceId" #menu>
            <router-link :to="teamWorkspaceSettings(teamId, g.teamWorkspaceId)" data-test="team-workspace-settings" :aria-label="`${g.name} settings`" title="Settings"
                         :class="[SIDEBAR_ROW_BUTTON, currentIn(g).length ? 'right-[26px]' : 'right-1']">
              <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.75" aria-hidden="true">
                <path stroke-linecap="round" stroke-linejoin="round" :d="COG" />
              </svg>
            </router-link>
          </template>
        </SidebarWorkspaceRow>
        <SidebarTaskRow v-for="(t, i) in rowsOf(g)" :key="t.id" data-test="team-member-task" :task="t.title" :tone="t.status" :name="t.owner?.name || t.owner?.email"
                        :to="link({ path: `/tasks/active/${t.workspaceId}/${t.id}`, query: { workspace: g.name } })"
                        :open="String(route.params.taskId) === String(t.id)" :first="i === 0" :last="i === rowsOf(g).length - 1">
          <template #icon><OwnerAvatar :owner="t.owner" /></template>
        </SidebarTaskRow>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, watch } from 'vue';
import { useRoute } from 'vue-router';
import { useTeamStore } from '../teamStore';
import { lostTeam, mePath, teamEvent, teamWorkspaceList, teamWorkspaceSettings, useTeamMode } from '../useTeamMode';
import { useTasksPage } from '../../../agentrq/frontend/src/composables/useTaskView';
import { useServerWait } from '../../../agentrq/frontend/src/composables/useServerWait';
import { useFoldedRows } from '../../../agentrq/frontend/src/composables/useFoldedRows';
import { coalesce, currentTask } from '../../../agentrq/frontend/src/composables/useWorkspaceOverview';
import { useEventBus } from '../../../agentrq/frontend/src/useEventBus';
import { SIDEBAR_ROW_BUTTON } from '../../../agentrq/frontend/src/utils/formStyles';
import { WORKSPACE_ICON } from '../../../agentrq/frontend/src/utils/icons';
import OwnerAvatar from '../../../agentrq/frontend/src/components/OwnerAvatar.vue';
import SidebarTaskRow from '../../../agentrq/frontend/src/components/SidebarTaskRow.vue';
import SidebarWorkspaceRow from '../../../agentrq/frontend/src/components/SidebarWorkspaceRow.vue';
import { useAddOns } from '../../../agentrq/frontend/src/addOnRegistry';
import { teamSections } from '../registry';

defineProps({
  expanded: { type: Boolean, default: true },
  showTooltip: { type: Function, default: () => {} },
  hideTooltip: { type: Function, default: () => {} },
});

const route = useRoute();
const store = useTeamStore();
const { teamId, link, leaveTeam } = useTeamMode();
const addOns = useAddOns();
const { tasksPage } = useTasksPage();

const rowClass = (active) => (active
  ? 'bg-gray-200 dark:bg-zinc-800 text-black dark:text-white'
  : 'text-gray-500 dark:text-zinc-400 hover:bg-gray-200 dark:hover:bg-zinc-700 hover:text-gray-900 dark:hover:text-zinc-50');

// The page on screen, as its path reads without the team.
const page = () => mePath(route.path);
// Whether the page on screen is the team workspace's settings.
const settingsOf = (g) => !!g.teamWorkspaceId && page().startsWith(`/team-workspaces/${encodeURIComponent(g.teamWorkspaceId)}/`);
const COG = 'M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065z M15 12a3 3 0 11-6 0 3 3 0 016 0z';

const items = [
  // The board is the tasks page's other view, reached from its header.
  { label: 'Tasks', to: '/tasks/active', icon: 'M4 5a1 1 0 011-1h3a1 1 0 011 1v14a1 1 0 01-1 1H5a1 1 0 01-1-1V5zM15 5a1 1 0 011-1h3a1 1 0 011 1v9a1 1 0 01-1 1h-3a1 1 0 01-1-1V5z', active: () => (page().startsWith('/tasks/') || page().startsWith('/kanban')) && !route.query.workspace },
  { label: 'Pano', to: '/pano', transform: 'rotate(-5 12 12)', icon: 'M5 4h14a1 1 0 0 1 1 1v10l-5 5H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1zM20 15h-4a1 1 0 0 0-1 1v4', active: () => page().startsWith('/pano') },
];

// Pano, then Tasks, in the Me sidebar's order (its Workspaces has no team
// page); the add-ons' sections that are on after Tasks, each lit on any of its pages.
const shownItems = computed(() => [
  items[1],
  { ...items[0], to: tasksPage.value },
  ...teamSections(addOns.value).filter((s) => s.nav).map((s) => ({ ...s.nav, active: () => s.pattern.test(page()) })),
]);

const loaded = computed(() => teamId.value in store.workspacesByTeam);
const workspaces = computed(() => teamWorkspaceList(store.workspacesOf(teamId.value)));

// Each member's current task in a team workspace, by the workspace it is in: a
// fork of theirs is one more. One with no task is only counted.
const currentIn = (g) => g.workspaceIds.map((id) => currentTask(store.currentTasksOf(teamId.value).filter((t) => String(t.workspaceId) === id))).filter(Boolean);
const workingIn = (g) => currentIn(g).filter((t) => t.status === 'ongoing').length;
const { isFolded, toggleFold } = useFoldedRows();
const foldKey = (g) => `team:${g.teamWorkspaceId || g.name}`;
const rowsOf = (g) => (isFolded(foldKey(g)) ? [] : currentIn(g));

const TASK_EVENTS = new Set(['task.created', 'task.updated', 'task.deleted', 'status.updated']);
const refreshTasks = coalesce(() => (teamId.value ? store.loadCurrentTasks(teamId.value) : undefined));
const { connect, disconnect, onEvent } = useEventBus(undefined, { buffer: false });
onEvent((ev) => { if (TASK_EVENTS.has(teamEvent(ev, teamId.value)?.type)) refreshTasks(); });
onMounted(connect);
onUnmounted(disconnect);

// Tried again while the server is away; another team drops the one waiting.
const { read, abandon } = useServerWait();
watch(teamId, async (id) => {
  abandon();
  if (!id) return;
  try {
    await read(() => store.loadWorkspaces(id));
    refreshTasks();
  } catch (err) {
    // Removed from the team, or it is gone: back to Me, saying so (§9).
    if (lostTeam(err)) leaveTeam();
  }
}, { immediate: true });
</script>
