// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"bytes"
	_ "embed"
	"html/template"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
)

//go:embed unsubscribe.html.tmpl
var unsubscribeHTML string

var unsubscribeTemplate = template.Must(template.New("unsubscribe").Parse(unsubscribeHTML))

var unsubscribePages = map[entity.UnsubscribeState]struct{ Heading, Words, Button string }{
	entity.UnsubscribeAsk:     {"Unsubscribe from these emails?", "You will get no more emails in which we ask about your plan or your trial. Emails that your account needs still come: about signing in, invitations, payments, the end of a trial and the deletion of data.", "Unsubscribe"},
	entity.UnsubscribeDone:    {"You are unsubscribed", "We will not write to this address about your plan or your trial any more. Emails that your account needs still come.", ""},
	entity.UnsubscribeFailed:  {"That did not work", "You are still subscribed. Please try again.", "Try again"},
	entity.UnsubscribeBadLink: {"This link does not work", "It may have been cut off. Open it again from the email, or reply to the email and ask us to stop.", ""},
}

// UnsubscribeStateToPage is the page for state.
func UnsubscribeStateToPage(state entity.UnsubscribeState) []byte {
	var out bytes.Buffer
	// It writes to memory, from data the template always takes.
	_ = unsubscribeTemplate.Execute(&out, unsubscribePages[state])
	return out.Bytes()
}
