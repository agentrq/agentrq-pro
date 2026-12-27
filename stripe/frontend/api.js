// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

async function get(url) {
  const res = await fetch(url)
  if (!res.ok) throw new Error('Loading failed. Try again.')
  return res.json()
}

export const fetchPlans = () => get('/admin/v1/addons/stripe/plans')
export const fetchBilling = () => get('/api/v1/billing')
