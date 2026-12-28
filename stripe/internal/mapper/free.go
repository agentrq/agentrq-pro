// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"encoding/json"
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
		FreeEndsAt: timeToModel(s.FreeEndsAt), FreeTold: toldToModel[s.FreeTold], FreeToldAt: timeToModel(s.FreeToldAt), Readings: s.Readings,
	}
	if !next.IsZero() {
		out.FreeNoticeAt = next.Unix()
	}
	return out
}

// EndFreeToModel names the organizations that e is for.
func EndFreeToModel(e entity.EndFree) model.FreeWhich {
	return model.FreeWhich{OrganizationID: e.OrganizationID, EndsAt: timeToModel(e.Was)}
}

// IDToView is an organization's id as the API and the audit log have it.
func IDToView(id int64) string { return monoflake.ID(id).String() }

// TimeToModel is a time as a column has it; null for zero.
func TimeToModel(t time.Time) *time.Time { return timeToModel(t) }

// FreeEndingsToEntity are the dates among rows, and how many organizations
// there are with those that have none.
func FreeEndingsToEntity(rows []model.FreeEnding) (all int64, out []entity.FreeEnding) {
	for _, r := range rows {
		all += r.Organizations
		if r.EndsAt != nil {
			out = append(out, entity.FreeEnding{EndsAt: r.EndsAt.UTC(), Organizations: r.Organizations, Untold: r.Untold})
		}
	}
	return all, out
}

// FreeOrganizationsToEntity are rows as they are worked on.
func FreeOrganizationsToEntity(rows []model.FreeOrganization) []entity.FreeOrganization {
	out := make([]entity.FreeOrganization, len(rows))
	for i, r := range rows {
		out[i] = entity.FreeOrganization{ID: r.ID, Name: r.Name, EndsAt: timeToEntity(r.FreeEndsAt)}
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
	out := entity.EndFree{EndsAt: timeToEntity(v.EndsAt), Was: timeToEntity(v.Was)}
	if v.OrganizationID != "" {
		out.OrganizationID = monoflake.IDFromBase62(v.OrganizationID).Int64()
		return out, out.OrganizationID > 0 && IDToView(out.OrganizationID) == v.OrganizationID
	}
	return out, true
}

// FindRequestToEntity is the email address that an admin looks for, and false
// for none.
func FindRequestToEntity(body []byte) (string, bool) {
	var v view.FindRequest
	return v.Email, json.Unmarshal(body, &v) == nil && v.Email != ""
}

// FreePlanToView is the end of the Free plan as an admin sees it.
func FreePlanToView(p entity.FreePlan) view.FreePlanResponse {
	out := view.FreePlanResponse{Organizations: p.Organizations, Mail: p.Mail, Endings: make([]view.FreeEnding, len(p.Endings))}
	for i, e := range p.Endings {
		out.Endings[i] = view.FreeEnding{EndsAt: e.EndsAt, Organizations: e.Organizations, Untold: e.Untold}
	}
	return out
}

// EndedFreeToView is the same after a change of so many organizations.
func EndedFreeToView(p entity.FreePlan, changed int64) view.EndFreeResponse {
	return view.EndFreeResponse{FreePlanResponse: FreePlanToView(p), Changed: changed}
}

// FreeOrganizationsToView are those found.
func FreeOrganizationsToView(found []entity.FreeOrganization) view.FindResponse {
	out := view.FindResponse{Organizations: make([]view.FreeOrganization, len(found))}
	for i, o := range found {
		out.Organizations[i] = view.FreeOrganization{ID: IDToView(o.ID), Name: o.Name, EndsAt: timeToModel(o.EndsAt)}
	}
	return out
}
