// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package entity

import (
	"testing"
	"time"
)

// On Free the date counts that its admins were told, and once that is over it is
// as after a subscription.
func TestDeletesAfterFree(t *testing.T) {
	ends, date := time.Unix(1000, 0), time.Unix(2000, 0)
	on := Subscription{Status: StatusFree, FreeEndsAt: ends, FreeDeletesAt: date, FreeDeletesTold: date}
	if got := on.DeletesAt(); !got.Equal(date) || on.IsOver() {
		t.Errorf("on Free, deleted at %v", got)
	}
	untold, stays := on, on
	untold.FreeDeletesTold, stays.FreeEndsAt = ends, time.Time{}
	if a, b := untold.DeletesAt(), stays.DeletesAt(); !a.IsZero() || !b.IsZero() {
		t.Errorf("deleted at %v that nobody was told, and at %v though Free goes on", a, b)
	}
	over := Subscription{Status: StatusFreeEnded, EndedAt: ends, FreeDeletesAt: ends, Canceled: Canceled{EndedAt: ends, DeletesAt: date, DeletedAt: date}}
	if got := over.DeletesAt(); !got.Equal(date) || !over.DataDeletedAt().Equal(date) || !over.IsFreeOver() || over.IsCanceled() || !over.IsOver() {
		t.Errorf("after Free, deleted at %v", got)
	}
	over.Reopened = true
	if over.IsOver() || !over.DeletesAt().IsZero() {
		t.Error("deleted with an admin to decide")
	}
}

func TestDeletesAt(t *testing.T) {
	ended, date := time.Unix(1000, 0), time.Unix(2000, 0)
	is := Subscription{Status: StatusEnded, EndedAt: ended, Canceled: Canceled{EndedAt: ended, Told: CanceledToldDate, DeletesAt: date}}
	if !is.IsCanceled() || !is.DeletesAt().Equal(date) {
		t.Errorf("deleted at %v", is.DeletesAt())
	}
	for name, change := range map[string]func(*Subscription){
		"subscribed again":               func(s *Subscription) { s.Status = StatusTrial },
		"being retried":                  func(s *Subscription) { s.Status = StatusPastDue },
		"on a Free plan":                 func(s *Subscription) { s.Status = StatusFree },
		"beside another that runs":       func(s *Subscription) { s.UnknownPrice = true },
		"at no time":                     func(s *Subscription) { s.EndedAt = time.Time{} },
		"told of an earlier end":         func(s *Subscription) { s.EndedAt = ended.Add(time.Second) },
		"told of the end, but no date":   func(s *Subscription) { s.Canceled.DeletesAt = time.Time{} },
		"with a status not known so far": func(s *Subscription) { s.Status = StatusUnknown },
	} {
		s := is
		s.Canceled.DeletedAt, s.Reopened = date, true
		if s.DataDeletedAt() != date {
			t.Errorf("deleted, with an admin to decide: %v", s.DataDeletedAt())
		}
		s.Reopened = false
		if change(&s); !s.DeletesAt().IsZero() {
			t.Errorf("%s: deleted at %v", name, s.DeletesAt())
		}
		if known := name == "told of the end, but no date"; s.DataDeletedAt().IsZero() == known {
			t.Errorf("%s: was deleted at %v", name, s.DataDeletedAt())
		}
	}
}
