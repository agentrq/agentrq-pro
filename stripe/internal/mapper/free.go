// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

var (
	toldToEntity = map[model.Told]entity.Told{
		model.ToldNothing: entity.ToldNothing, model.ToldFirst: entity.ToldFirst, model.ToldWeek: entity.ToldWeek, model.ToldDay: entity.ToldDay, model.ToldEarlier: entity.ToldEarlier, model.ToldNobody: entity.ToldNobody,
	}
	toldToModel = map[entity.Told]model.Told{
		entity.ToldNothing: model.ToldNothing, entity.ToldFirst: model.ToldFirst, entity.ToldWeek: model.ToldWeek, entity.ToldDay: model.ToldDay, entity.ToldEarlier: model.ToldEarlier, entity.ToldNobody: model.ToldNobody,
	}
)

// FreeToModel are the columns that the end of the Free plan writes of s, which
// is seen to again at next; zero for never.
func FreeToModel(s entity.Subscription, next, now time.Time) model.Subscription {
	out := model.Subscription{
		OrganizationID: s.OrganizationID, UpdatedAt: now, Status: StatusToModel(s.Status), EndedAt: timeToModel(s.EndedAt),
		FreeDeletesAt: timeToModel(s.FreeDeletesAt), FreeDeletesTold: timeToModel(s.FreeDeletesTold),
		FreeEndsAt: timeToModel(s.FreeEndsAt), FreeTold: toldToModel[s.FreeTold], FreeToldAt: timeToModel(s.FreeToldAt), Readings: s.Readings,
	}
	if !next.IsZero() {
		out.FreeNoticeAt = next.Unix()
	}
	return out
}

// FreeEndedToModel is FreeToModel for a plan that ends now, with what is to
// become of the data after it, which is seen to at next; zero for never.
func FreeEndedToModel(s entity.Subscription, next, now time.Time) model.Subscription {
	out, free := CanceledToModel(s, next, now), FreeToModel(s, time.Time{}, now)
	out.Status, out.EndedAt, out.Readings = free.Status, free.EndedAt, free.Readings
	out.FreeDeletesAt, out.FreeToldAt = free.FreeDeletesAt, free.FreeToldAt
	return out
}

// EndFreeToModel names the organizations that e is for, and is the dates they
// get.
func EndFreeToModel(e entity.EndFree) (model.FreeWhich, model.FreeDates) {
	return model.FreeWhich{OrganizationID: e.OrganizationID, FreeDates: FreeDatesToModel(e.Was, e.WasDeletes)}, FreeDatesToModel(e.EndsAt, e.DeletesAt)
}

// FreeDatesToModel are the two dates as stored; null for zero.
func FreeDatesToModel(ends, deletes time.Time) model.FreeDates {
	return model.FreeDates{EndsAt: timeToModel(ends), DeletesAt: timeToModel(deletes)}
}

// IDToView is an organization's id as the API and the audit log have it.
func IDToView(id int64) string { return monoflake.ID(id).String() }

// TimeToModel is a time as a column has it; null for zero.
func TimeToModel(t time.Time) *time.Time { return timeToModel(t) }

// FreeEndingsToEntity are the dates among rows, and how many organizations
// there are with those that have none: all that can end, and those that are
// exempt.
func FreeEndingsToEntity(rows []model.FreeEnding) (all, kept int64, out []entity.FreeEnding) {
	for _, r := range rows {
		if r.Kept {
			kept += r.Organizations
			continue
		}
		all += r.Organizations
		if r.EndsAt != nil {
			out = append(out, entity.FreeEnding{EndsAt: r.EndsAt.UTC(), DeletesAt: timeToEntity(r.DeletesAt), Organizations: r.Organizations, Untold: r.Untold})
		}
	}
	return all, kept, out
}

// FreeDeletionsToEntity are the organizations whose plan has ended by the date
// for their data, those without one first, and how many had it deleted.
func FreeDeletionsToEntity(rows []model.FreeDeletion) (deleted int64, out []entity.FreeEnding) {
	for _, r := range rows {
		if r.Deleted {
			deleted += r.Organizations
			continue
		}
		at, untold := afterFree(r.SetAt, r.ToldAt), int64(0)
		if r.SetAt != nil && r.ToldAt == nil {
			untold = r.Organizations
		}
		i := slices.IndexFunc(out, func(e entity.FreeEnding) bool { return e.DeletesAt.Equal(at) })
		if i < 0 {
			i, out = len(out), append(out, entity.FreeEnding{DeletesAt: at})
		}
		out[i].Organizations, out[i].Untold = out[i].Organizations+r.Organizations, out[i].Untold+untold
	}
	slices.SortFunc(out, func(a, b entity.FreeEnding) int { return a.DeletesAt.Compare(b.DeletesAt) })
	return deleted, out
}

// afterFree is when the data goes after the end of Free: at the time that the
// organization's admins were told, which can be later than the one that was set.
func afterFree(set, told *time.Time) time.Time {
	if told != nil {
		return told.UTC()
	}
	return timeToEntity(set)
}

// FreeOrganizationsToEntity are rows with what becomes of each.
func FreeOrganizationsToEntity(rows []model.FreeOrganization) []entity.FreeOrganization {
	out := make([]entity.FreeOrganization, len(rows))
	for i, r := range rows {
		out[i] = entity.FreeOrganization{ID: r.ID, Name: r.Name, Status: StatusToEntity(r.Status), Kept: r.FreeKept}
		switch {
		case r.Status == model.StatusFree:
			out[i].EndsAt, out[i].DeletesAt = timeToEntity(r.FreeEndsAt), timeToEntity(r.FreeDeletesAt)
		case r.CanceledTold == model.CanceledDeleted:
			out[i].DeletedAt = timeToEntity(r.CanceledDeletedAt)
		case r.Status == model.StatusFreeEnded:
			out[i].DeletesAt = afterFree(r.FreeDeletesAt, r.CanceledDeletesAt)
		}
	}
	return out
}

// EndFreeRequestToEntity is what an admin asks for, and false for what is no
// JSON or names no organization that can be.
func EndFreeRequestToEntity(body []byte) (entity.EndFree, bool) {
	var v view.EndFreeRequest
	if json.Unmarshal(body, &v) != nil {
		return entity.EndFree{}, false
	}
	out := entity.EndFree{EndsAt: timeToEntity(v.EndsAt), DeletesAt: timeToEntity(v.DeletesAt), Was: timeToEntity(v.Was), WasDeletes: timeToEntity(v.WasDeletes)}
	if v.OrganizationID != "" {
		id, ok := organizationID(v.OrganizationID)
		out.OrganizationID = id
		return out, ok
	}
	return out, true
}

// organizationID is an id as a request has it, and false for what is none.
func organizationID(v string) (int64, bool) {
	id := monoflake.IDFromBase62(v).Int64()
	return id, id > 0 && IDToView(id) == v
}

// DeleteFreeRequestToEntity is what an admin asks for, and false for what is no
// JSON.
func DeleteFreeRequestToEntity(body []byte) (entity.DeleteFree, bool) {
	var v view.DeleteFreeRequest
	if json.Unmarshal(body, &v) != nil {
		return entity.DeleteFree{}, false
	}
	return entity.DeleteFree{DeletesAt: timeToEntity(v.DeletesAt), Was: timeToEntity(v.Was)}, true
}

// KeepFreeRequestToEntity is what an admin asks for, and false for what is no
// JSON, names no organization that can be or does not say which.
func KeepFreeRequestToEntity(body []byte) (entity.KeepFree, bool) {
	var v view.KeepFreeRequest
	if json.Unmarshal(body, &v) != nil || v.Keep == nil {
		return entity.KeepFree{}, false
	}
	id, ok := organizationID(v.OrganizationID)
	return entity.KeepFree{OrganizationID: id, Keep: *v.Keep}, ok
}

// MostToEntity is how many a request asks for, 0 for as many as there are at
// first, and false for no number.
func MostToEntity(v string) (int, bool) {
	if v == "" {
		return 0, true
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 0
}

// FindRequestToEntity is the email address that an admin looks for, and false
// for none.
func FindRequestToEntity(body []byte) (string, bool) {
	var v view.FindRequest
	return v.Email, json.Unmarshal(body, &v) == nil && v.Email != ""
}

// FreePlanToView is the end of the Free plan as an admin sees it.
func FreePlanToView(p entity.FreePlan) view.FreePlanResponse {
	return view.FreePlanResponse{Organizations: p.Organizations, Kept: p.Kept, Mail: p.Mail, Selling: p.Selling, Endings: freeEndingsToView(p.Endings), Ended: freeEndingsToView(p.Ended), Deleted: p.Deleted}
}

func freeEndingsToView(endings []entity.FreeEnding) []view.FreeEnding {
	out := make([]view.FreeEnding, len(endings))
	for i, e := range endings {
		out[i] = view.FreeEnding{EndsAt: timeToModel(e.EndsAt), DeletesAt: timeToModel(e.DeletesAt), Organizations: e.Organizations, Untold: e.Untold}
	}
	return out
}

// EndedFreeToView is the same after a change of so many organizations.
func EndedFreeToView(p entity.FreePlan, changed int64) view.EndFreeResponse {
	return view.EndFreeResponse{FreePlanResponse: FreePlanToView(p), Changed: changed}
}

// FreeOrganizationsToView are those found.
func FreeOrganizationsToView(found []entity.FreeOrganization) view.FindResponse {
	return view.FindResponse{Organizations: freeOrganizationsToView(found)}
}

func freeOrganizationsToView(of []entity.FreeOrganization) []view.FreeOrganization {
	out := make([]view.FreeOrganization, len(of))
	for i, o := range of {
		out[i] = view.FreeOrganization{ID: IDToView(o.ID), Name: o.Name, Admins: append([]string{}, o.Admins...), Status: statusNames[o.Status], Kept: o.Kept, EndsAt: timeToModel(o.EndsAt), DeletesAt: timeToModel(o.DeletesAt), DeletedAt: timeToModel(o.DeletedAt)}
	}
	return out
}

// FreeListToView are some of those that have or had the plan.
func FreeListToView(p entity.FreeOrganizations) view.FreeListResponse {
	return view.FreeListResponse{Organizations: freeOrganizationsToView(p.Organizations), Count: p.Count}
}
