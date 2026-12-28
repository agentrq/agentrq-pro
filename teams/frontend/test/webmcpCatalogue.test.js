// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/**
 * The WebMCP catalogue with every add-on here on, as the app's build lists
 * them (scripts/link.sh): held to the rules AgentRQ holds its own to, whose
 * limits are the whole announcement's, and each add-on's REST calls mirrored
 * by a tool, so an agent can do what the pages can.
 */
import { describe, it, expect, vi } from 'vitest'

import { createToolCatalogue } from '../../../agentrq/frontend/src/webmcp/tools'
import { calledBy, catalogueRules, recordingApi } from '../../../agentrq/frontend/test/webmcpRules.js'
import addOns from '../../../agentrq/frontend/addons/external.js'

const build = (api) => createToolCatalogue({
  api,
  navigate: vi.fn().mockResolvedValue(undefined),
  currentPage: () => ({ path: '/', params: {}, query: {} }),
  addOns,
})

describe('the catalogue with every add-on on', () => {
  it('has every add-on here, Teams before the one that builds on it', () => {
    expect(addOns.map((a) => a.name)).toEqual(['teams', 'authn', 'authz', 'limits', 'projects', 'stripe', 'webhook'])
  })

  const catalogue = build(recordingApi().stub)
  it.each(catalogueRules)('%s', (_what, check) => check(catalogue))
})

describe('parity with the add-ons\' interfaces', () => {
  const used = calledBy(build)

  it.each(addOns.flatMap((a) => Object.keys(a.api ?? {}).map((name) => [a.name, name])))('%s exposes %s', async (_addOn, name) => {
    expect(await used).toContain(name)
  })
})
