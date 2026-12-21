// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The client the add-on's code imports: the app's, Teams' calls and the
// projects calls, so a view or a test reaches all of them through one module.
export * from '../../agentrq/frontend/src/api';
export * from '../../agentrq/frontend/addons/teams/api';
export * from './projectApi';
