// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * AgentRQ's add-on for tests, "boards", with a part of a team in Teams'
 * registry (`teams`, ../README.md): its team pages are /boards. Its tool is
 * there through the registry alone, so only while Teams is on too.
 */
import { defineComponent, h } from 'vue'
import { boards as core } from '../../../agentrq/frontend/test/addOnFixture.js'

export const BoardsPage = defineComponent({ setup: () => () => h('p', { 'data-test': 'boards-page' }, 'Boards') })
export const BoardsPart = defineComponent({
  props: { team: Object },
  setup: (props) => () => h('p', { 'data-test': 'boards-part' }, `Boards of ${props.team?.name}`),
})

export const boards = {
  ...core,
  webmcp: (kit) => {
    const { tools: _, ...rest } = core.webmcp(kit)
    return rest
  },
  teams: {
    pages: [
      { path: '/boards', component: () => Promise.resolve({ default: BoardsPage }) },
      { path: '/boards/:boardId', component: BoardsPage, meta: { remount: true } },
    ],
    sections: [{
      pattern: /^\/boards(\/|$)/,
      landing: '/boards',
      editable: true,
      nav: { label: 'Boards', to: '/boards', icon: 'M2 2h12v12H2z', grid: 16 },
    }],
    settingsParts: [BoardsPart],
    webmcp: (kit) => ({
      pages: ['boards'],
      reads: (api) => ({ boards: ({ teamId }) => api.listBoards(teamId) }),
      readsText: ' boards (a team\'s boards): an event trigger\'s targetId.',
      readFields: { q: kit.str('For boards: words in the name.') },
      tools: (api) => [
        kit.tool({
          name: 'readBoards',
          description: 'Read a team\'s boards.',
          properties: { teamId: kit.TEAM_ID },
          required: ['teamId'],
          readOnly: true,
          run: ({ teamId }) => api.listBoards(teamId),
        }),
      ],
    }),
  },
}
