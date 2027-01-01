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

// stillCome is what nobody can turn off here. News of new features is AgentRQ's own
// setting, off until somebody turns it on.
const stillCome = "Emails that your account needs still come: about signing in, invitations, payments, the end of a trial and the deletion of data. So does news about new features, if you turned it on."

var unsubscribePages = map[entity.UnsubscribeState]struct{ Heading, Words, Button string }{
	entity.UnsubscribeAsk:     {"Unsubscribe from these emails?", "You will get no more emails from our team about AgentRQ: news, tips and questions. " + stillCome, "Unsubscribe"},
	entity.UnsubscribeDone:    {"You are unsubscribed", "You get no more emails from our team about AgentRQ: news, tips and questions. " + stillCome + " You can turn our emails on again in your settings, under Notifications.", ""},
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
