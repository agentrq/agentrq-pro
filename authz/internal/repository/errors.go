// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package repository

type err string

func (e err) Error() string { return string(e) }

const (
	// ErrNoRelation is an object no organization is known for.
	ErrNoRelation err = "the object has no organization"
	// ErrNoObject is an object that is not there, or is nobody's, as a
	// built-in hook is.
	ErrNoObject err = "no such object"
	// ErrObjectType is a kind of object this add-on does not know.
	ErrObjectType err = "no such type of object"
	// ErrCounts is a CatchUp after which some object has no organization, or
	// one its owner is not in.
	ErrCounts err = "not every object has its organization"
	// ErrFillUnread is a CatchUp that cannot know whether it is the first.
	ErrFillUnread err = "read whether the objects were ever given their organizations"
)
