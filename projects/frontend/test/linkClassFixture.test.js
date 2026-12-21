// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The server's link classifier (linkclass, in Go) and the Links panel's
// classifyLink read the same cases, with the same origins, so they cannot
// drift: a link at any of this server's origins is its own, at another
// region's it is a page elsewhere.

import { describe, it, expect } from 'vitest';
import fixture from '../../internal/linkclass/testdata/classify.json';
import { classifyLink } from '../../../agentrq/frontend/src/composables/useTaskLinks';
import { ISSUE_LINK_PATH } from '../utils/projects';
import { addPageModes } from '../../../agentrq/frontend/src/pageModes';
import teamPageMode from '../../../agentrq/frontend/addons/teams/pageMode';

// Teams' page mode, as the app adds it: a page under a team is the page without it.
addPageModes([{ ...teamPageMode, addOn: 'teams' }]);

describe('classify.json', () => {
  it.each(fixture.cases.map((c) => [c.href, c]))('%s', (_, c) => {
    const got = classifyLink({ href: c.href, text: c.text || '' }, fixture.origins, [ISSUE_LINK_PATH]);
    if (!c.want) {
      expect(got).toBeNull();
      return;
    }
    expect({ kind: got.kind, key: got.key, label: got.label }).toEqual({ kind: c.want.kind, key: c.want.key, label: c.want.label });
  });
});
