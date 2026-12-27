// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

/** What the button that takes a plan says: the trial is once for each organization. */
export const takeLabel = (offer, trialUsed) => (trialUsed || !offer.trialDays ? `Subscribe to ${offer.name}` : `Try it for ${offer.trialDays} days`)
