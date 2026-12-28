// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

const DEFAULT = '__DEFAULT__'
const number = (n) => Number(n).toLocaleString('en-US')

/** What a plan says of a limit, "Default" where it follows the system's. */
export function planSays(plan, { key, unit }) {
  // The plan has a number for each person, and more can be paid for.
  if (key === 'agents' && plan.agentsIncluded) return `${number(plan.agentsIncluded)} per person`
  const value = plan.limits.find((l) => l.kind === key)?.value ?? DEFAULT
  if (value === DEFAULT) return 'Default'
  if (value === 'unlimited') return 'Unlimited'
  // A unit is a plural, "days".
  return unit ? `${number(value)} ${value === '1' ? unit.replace(/s$/, '') : unit}` : number(value)
}
