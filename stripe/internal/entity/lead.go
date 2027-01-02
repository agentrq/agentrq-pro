// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"cmp"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// LeadReason is why an organization without a subscription is on the admins'
// list.
type LeadReason uint8

const (
	LeadUnknown LeadReason = iota
	// LeadNoPlan has no plan, and opened no payment page since.
	LeadNoPlan
	// LeadPayment opened one and did not pay.
	LeadPayment
	// LeadTrialEnds has a trial that ends within LeadTrialEndsIn.
	LeadTrialEnds
	// LeadTrialIdle has a trial, and no agent of it ever connected.
	LeadTrialIdle
)

// LeadReasons are all of them, in the order a page shows them.
var LeadReasons = []LeadReason{LeadPayment, LeadNoPlan, LeadTrialEnds, LeadTrialIdle}

const (
	// LeadTrialEndsIn is how long before its end a trial is on the list.
	LeadTrialEndsIn = 3 * 24 * time.Hour
	// LeadAgain is how long after an email another one to the same person is
	// warned of.
	LeadAgain = 14 * 24 * time.Hour
	// LeadPage is how many are on a page.
	LeadPage = 50
	// The most letters of what an admin writes.
	LeadNoteMost, LeadSubjectMost, LeadBodyMost = 4000, 200, 10000
	// companyMost and addressMost are those of the sender's.
	companyMost, addressMost = 100, 300
	// bccMost is how many addresses can get a copy.
	bccMost = 5
)

// LeadSince is a reason, and since when it is so.
type LeadSince struct {
	Reason LeadReason
	Since  time.Time
}

// LeadFacts are what is known of an organization that may be on the list.
type LeadFacts struct {
	Status Status
	// CreatedAt is since when it has no plan, where it never had one; the others
	// are as in Subscription.
	CreatedAt, BeganAt, EndedAt, PaidUntil, PayableUntil time.Time
	CheckoutPlanID                                       int16
	// OpenedAt is when its last payment page was made; zero for none.
	OpenedAt time.Time
	// Idle is whether it is known that no agent of it ever connected.
	Idle bool
}

// Reasons are why it is on the list at now, the latest first; none when it is
// not. A payment page counts once Stripe was asked after its end: until then
// somebody may be paying on it, and with Stripe away nobody knows.
func (f LeadFacts) Reasons(now time.Time) []LeadSince {
	var out []LeadSince
	switch f.Status {
	case StatusNone, StatusEnded, StatusFreeEnded:
		since := f.CreatedAt
		if f.Status != StatusNone && !f.EndedAt.IsZero() {
			since = f.EndedAt
		}
		if f.OpenedAt.After(since) && f.CheckoutPlanID == PlanNone && f.PayableUntil.Before(now) {
			// Since it was over: whoever was done with the lead while the page was
			// open knew nothing of it.
			over := f.OpenedAt
			if f.PayableUntil.After(over) {
				over = f.PayableUntil
			}
			return []LeadSince{{LeadPayment, over}}
		}
		return []LeadSince{{LeadNoPlan, since}}
	case StatusTrial:
		if ends := f.PaidUntil; !ends.IsZero() && !now.Before(ends.Add(-LeadTrialEndsIn)) {
			out = append(out, LeadSince{LeadTrialEnds, ends.Add(-LeadTrialEndsIn)})
		}
		if f.Idle {
			since := f.BeganAt
			if since.IsZero() {
				since = f.CreatedAt
			}
			out = append(out, LeadSince{LeadTrialIdle, since})
		}
	}
	slices.SortStableFunc(out, func(a, b LeadSince) int { return b.Since.Compare(a.Since) })
	return out
}

// Lead is an organization on the list, with what the admins wrote down about it.
// One that an admin searched for may have no Reasons and be on no list, and is a
// person alone, without OrganizationID, where they founded none.
type Lead struct {
	OrganizationID, UserID int64
	Status                 Status
	// Organization is what it is called, and Name and Email whose it is.
	Organization, Name, Email string
	Reasons                   []LeadSince
	// TrialEndsAt is when its trial ends; zero without one.
	TrialEndsAt time.Time
	Note        string
	// ContactedAt is when an admin last wrote to them, and DoneAt when one was
	// done with it; zero for not. The ids are those admins'.
	ContactedAt, DoneAt           time.Time
	ContactedAdminID, DoneAdminID int64
	// Unsubscribed is an address that wants no more of these emails.
	Unsubscribed bool
	Revision     int64
}

// ID is the organization's, or the person's for one without.
func (l Lead) ID() int64 { return cmp.Or(l.OrganizationID, l.UserID) }

// Since is since when it is on the list.
func (l Lead) Since() time.Time {
	if len(l.Reasons) == 0 {
		return time.Time{}
	}
	return l.Reasons[0].Since
}

// Done is whether an admin is done with it, and nothing new came since.
func (l Lead) Done() bool { return !l.DoneAt.IsZero() && !l.Since().After(l.DoneAt) }

// Has is whether it is on the list for r; for LeadUnknown, for any reason.
func (l Lead) Has(r LeadReason) bool {
	return r == LeadUnknown && len(l.Reasons) > 0 || slices.ContainsFunc(l.Reasons, func(s LeadSince) bool { return s.Reason == r })
}

// SortLeads puts the latest first.
func SortLeads(all []Lead) {
	slices.SortFunc(all, func(a, b Lead) int {
		return cmp.Or(b.Since().Compare(a.Since()), cmp.Compare(b.OrganizationID, a.OrganizationID))
	})
}

// LeadQuery asks for the page Page, from 1 on, of those on the list for Reason,
// LeadUnknown for all.
type LeadQuery struct {
	Reason LeadReason
	Page   int
}

// Leads is a page of the list. Count is how many there are for the reason that
// was asked for, and Counts for each; Free is how many have the plan that an
// admin gives, which is called FreeName, and are on no list until it ends.
type Leads struct {
	Leads    []Lead
	Count    int
	Page     int
	Counts   map[LeadReason]int
	Free     int64
	FreeName string
	// Lacks is why nobody can be written to from here; "" when they can.
	Lacks string
}

// LeadChange is what an admin writes down about one; nil for what stays.
type LeadChange struct {
	OrganizationID, AdminID int64
	Note                    *string
	Done                    *bool
	// Contacted is that they wrote to or talked with the person elsewhere.
	Contacted bool
	// Revision is that of the row they saw.
	Revision int64
	// Found is that they saw it on no list, as one they searched for.
	Found bool
}

// Check refuses a note that is too long.
func (c LeadChange) Check() error {
	if c.Note != nil && utf8.RuneCountInString(*c.Note) > LeadNoteMost {
		return WrongError{Field: "note", Text: "The note is too long: at most 4,000 characters."}
	}
	return nil
}

// Letter is an email from an admin to whose organization it is, or to a person
// without one. ID is as a Lead has it. Of a new one Subject and Body are the words
// to begin with.
type Letter struct {
	ID, AdminID   int64
	Organization  string
	Name, Email   string
	Reason        LeadReason
	Subject, Body string
	// ContactedAt is when somebody last wrote to the person from here, for any
	// organization of theirs, as the admin was told; zero for never.
	ContactedAt      time.Time
	ContactedAdminID int64
	Unsubscribed     bool
	// Bcc are the addresses that get a copy, as CheckBcc takes them; nil for those
	// of the setting. Found is as in LeadChange.
	Bcc   *string
	Found bool
}

// Sent is the lead after an email, which went. NoCopy are the addresses that
// should have had a copy and did not get it.
type Sent struct {
	Lead   Lead
	NoCopy []string
}

// Check is why it cannot be sent as it is written, a WrongError.
func (l Letter) Check() error {
	subject, body := strings.TrimSpace(l.Subject), strings.TrimSpace(l.Body)
	switch {
	case subject == "":
		return WrongError{Field: "subject", Text: "Write a subject."}
	case utf8.RuneCountInString(subject) > LeadSubjectMost:
		return WrongError{Field: "subject", Text: "The subject is too long: at most 200 characters."}
	case strings.ContainsFunc(subject, unicode.IsControl):
		return WrongError{Field: "subject", Text: "The subject has to be one line."}
	case body == "":
		return WrongError{Field: "body", Text: "Write a text."}
	case utf8.RuneCountInString(body) > LeadBodyMost:
		return WrongError{Field: "body", Text: "The text is too long: at most 10,000 characters."}
	}
	return nil
}

// FollowUp is how the admins follow up on those on the list: Company and Address
// are who sends the emails, as the law has them say, and ReplyTo is where the
// answers go. AlertTo is who is told of somebody new, "" for nobody, and Bcc who
// gets a copy of each, as CheckBcc takes it.
type FollowUp struct {
	Company, Address, ReplyTo, AlertTo, Bcc string
}

// CheckFollowUp is what of it cannot be used. alerts is whether somebody is to be
// told of who is new.
func CheckFollowUp(f FollowUp, alerts bool) error {
	if alerts && f.AlertTo == "" {
		return errors.New("stripe: followUpAlertsTo has to be set while followUpAlerts is on")
	}
	for _, a := range []struct{ key, address string }{{"followUpReplyTo", f.ReplyTo}, {"followUpAlertsTo", f.AlertTo}} {
		if a.address != "" && !isAddress(a.address) {
			return errors.New("stripe: " + a.key + " has to be an email address alone, such as help@example.com")
		}
	}
	if _, err := CheckBcc(f.Bcc); err != nil {
		return fmt.Errorf("stripe: followUpBcc: %w", err)
	}
	for _, l := range []struct {
		key, line string
		most      int
	}{{"followUpCompany", f.Company, companyMost}, {"followUpAddress", f.Address, addressMost}} {
		if utf8.RuneCountInString(l.line) > l.most || strings.ContainsFunc(l.line, unicode.IsControl) {
			return fmt.Errorf("stripe: %s has to be one line of at most %d characters", l.key, l.most)
		}
	}
	return nil
}

func isAddress(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

// CheckBcc are the addresses in s, each once, with commas or spaces between them;
// a WrongError for what is none.
func CheckBcc(s string) ([]string, error) {
	var out []string
	for _, a := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
		if !isAddress(a) {
			return nil, WrongError{Field: "bcc", Text: "Write email addresses alone, such as help@example.com, with commas between them."}
		}
		if !slices.ContainsFunc(out, func(b string) bool { return strings.EqualFold(a, b) }) {
			out = append(out, a)
		}
	}
	if len(out) > bccMost {
		return nil, WrongError{Field: "bcc", Text: fmt.Sprintf("A copy can go to at most %d addresses.", bccMost)}
	}
	return out, nil
}

// Sender is who every email is from, as its end says: the company and its postal
// address. "" while one of them is missing.
func (f FollowUp) Sender() string {
	if f.Company == "" || f.Address == "" {
		return ""
	}
	return f.Company + ", " + f.Address
}

// Lacks is what has to be set before anybody can be written to; "" for nothing.
func (f FollowUp) Lacks() string { return f.lacks("Nobody can be written to yet.") }

// NewsLacks is the same of AgentRQ's news, which is as much from the team.
func (f FollowUp) NewsLacks() string { return f.lacks("News cannot be sent yet.") }

func (f FollowUp) lacks(what string) string {
	var missing []string
	for _, s := range []struct{ value, called string }{{f.Company, "the company's name"}, {f.Address, "its postal address"}, {f.ReplyTo, "an address for the answers"}} {
		if strings.TrimSpace(s.value) == "" {
			missing = append(missing, s.called)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	last := len(missing) - 1
	if last > 0 {
		missing = []string{strings.Join(missing[:last], ", ") + " and " + missing[last]}
	}
	return what + " Set " + missing[0] + " under Config, and restart the server."
}

const (
	// ErrNoLead is one that is not on the list any more.
	ErrNoLead err = "This organization is not on the list any more. Nothing was sent or saved."
	// ErrLeadChanged is one that somebody else changed since it was read.
	ErrLeadChanged err = "Another admin changed this since you opened it. Nothing was saved."
	// ErrContacted is a person that somebody wrote to since the admin looked.
	ErrContacted err = "Somebody has written to this person since you opened this. Nothing was sent."
	// ErrUnsubscribed is a person who wants no more of these emails.
	ErrUnsubscribed err = "This person unsubscribed from these emails. Nothing was sent."
	// ErrNotSent is an email that the mail server did not take.
	ErrNotSent err = "The mail server did not take the email. Nothing was sent."
	// ErrMaybeSent is a mail server that did not say whether it took the email.
	ErrMaybeSent err = "The mail server did not confirm the email. It may have been sent: send it again only if they can get it twice."
	// ErrBadLink is a link to unsubscribe that is none of ours.
	ErrBadLink err = "This link does not work."
)

// ErrWriteOff is that nobody can be written to, and why.
type ErrWriteOff struct{ Lacks string }

func (e ErrWriteOff) Error() string { return e.Lacks }

// LeadExport is what is kept of a person's organizations here, for the export of
// their data. UnsubscribedAt is zero while they are not, and UnsubscribedHow is
// how they were; Person is what is kept of them alone.
type LeadExport struct {
	Leads           []Lead
	UnsubscribedAt  time.Time
	UnsubscribedHow Unsubscribing
	Person          MailPerson
}

// Mail is an email as it goes out, to DeliverTo where that is set though its
// header names To. Footer is a line under the text, and Unsubscribe the address
// that ends such emails.
type Mail struct {
	To, Subject, DeliverTo, Body, Footer, ReplyTo, Unsubscribe string
}

// Contact is what somebody is called, and their email address.
type Contact struct{ Name, Email string }

// UnsubscribeState is what the page of a link to unsubscribe says.
type UnsubscribeState uint8

const (
	UnsubscribeAsk UnsubscribeState = iota
	UnsubscribeDone
	UnsubscribeFailed
	UnsubscribeBadLink
)
