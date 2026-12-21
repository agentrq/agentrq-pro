// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The imports add-on's part of the web app: Import data, under Export my data
// in the account's Your Data, and its block on the admin config page.
import { markRaw } from 'vue'
import ImportData from './components/ImportData.vue'
import { adminConfig } from './adminConfig'

export default {
  name: 'imports',
  // Raw: the app keeps the add-ons in a ref, which would make the component
  // reactive, and Vue warns of that.
  accountDataParts: [markRaw(ImportData)],
  adminConfig,
}
