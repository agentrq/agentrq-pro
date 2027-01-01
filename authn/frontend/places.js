// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// The organizations the signed-in person is in, as the profile menu last read
// them: what is offered only to who has another to go to asks here.
import { ref } from 'vue'
import { onForgetPerson } from '../../agentrq/frontend/src/utils/personState'

/** `[{ accountId, name, role, founder }]`, none until they are read. */
export const places = ref([])

onForgetPerson(() => { places.value = [] })
