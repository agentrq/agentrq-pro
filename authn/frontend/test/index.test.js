// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { loginErrorMessage } from '../../../agentrq/frontend/src/utils/loginRedirect.js'
import addOn from '../index.js'

const adminHelp = readFileSync(resolve(__dirname, '../../../agentrq/frontend/src/utils/adminConfigHelp.js'), 'utf-8')

describe('the sign-in add-on', () => {
  it('registers under the name the server knows it by', () => {
    expect(addOn.name).toBe('authn')
  })

  it('has each provider setting edited as the server edits its own', () => {
    expect(Object.keys(addOn.adminConfig.like)).toEqual(['authn.google', 'authn.github', 'authn.oauth2Providers'])
    for (const [own, like] of Object.entries(addOn.adminConfig.like)) {
      expect(like).toBe(own.replace('authn.', 'auth.'))
      // The server still has help for the setting named.
      expect(adminHelp).toContain(`'${like}':`)
    }
  })

  it('says what the block and its switch do', () => {
    expect(Object.keys(addOn.adminConfig.help)).toEqual(['authn', 'authn.enabled'])
  })

  it('warns who can sign in without a license, and once it is off', () => {
    expect(addOn.adminConfig.help.authn).toContain('only the root access token can sign in while this is on')
    expect(addOn.adminConfig.help.authn).toContain('the providers under Auth sign people in again')
  })

  // The login page shows nothing for a code it does not know. noAccountInRegion
  // is not one of these: the page answers it with links.
  it.each(['signInExpired', 'signInFailed', 'licenseUserLimit', 'googleEmailUnverified', 'githubEmailUnverified', 'oauth2EmailUnverified'])('sends %s, which the login page explains', (code) => {
    expect(readFileSync(resolve(__dirname, '../../internal/handler/handler.go'), 'utf-8')).toContain(code.replace(/^(google|github|oauth2)/, ''))
    expect(loginErrorMessage(code)).not.toBe('')
  })
})
