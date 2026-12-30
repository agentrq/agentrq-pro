// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package mapper

import (
	"time"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/stripe/internal/entity"
	"github.com/agentrq/agentrq-pro/stripe/internal/model"
	"github.com/agentrq/agentrq-pro/stripe/internal/view"
)

var (
	canceledToEntity = map[model.CanceledTold]entity.CanceledTold{
		model.CanceledUntold: entity.CanceledUntold, model.CanceledToldEnd: entity.CanceledToldEnd, model.CanceledToldDate: entity.CanceledToldDate, model.CanceledWarned: entity.CanceledWarned, model.CanceledDeleted: entity.CanceledDeleted,
	}
	canceledToModel = map[entity.CanceledTold]model.CanceledTold{
		entity.CanceledUntold: model.CanceledUntold, entity.CanceledToldEnd: model.CanceledToldEnd, entity.CanceledToldDate: model.CanceledToldDate, entity.CanceledWarned: model.CanceledWarned, entity.CanceledDeleted: model.CanceledDeleted,
	}
)

// CanceledToldToModel are told as stored.
func CanceledToldToModel(told ...entity.CanceledTold) []model.CanceledTold {
	out := make([]model.CanceledTold, len(told))
	for i, t := range told {
		out[i] = canceledToModel[t]
	}
	return out
}

// CanceledToModel are the columns of what the admins of s were told, which is
// seen to again at next; zero for never.
func CanceledToModel(s entity.Subscription, next, now time.Time) model.Subscription {
	out := model.Subscription{
		OrganizationID: s.OrganizationID, UpdatedAt: now, Status: StatusToModel(s.Status),
		CanceledEndedAt: timeToModel(s.Canceled.EndedAt), CanceledTold: canceledToModel[s.Canceled.Told], CanceledDeletesAt: timeToModel(s.Canceled.DeletesAt),
		CanceledWouldDeleteAt: timeToModel(s.Canceled.WouldDeleteAt), CanceledConfirmedAt: timeToModel(s.Canceled.ConfirmedAt), CanceledWouldWarn: s.Canceled.WouldWarn,
		CanceledDueAt: timeToModel(s.Canceled.DueAt), CanceledDeletingAt: timeToModel(s.Canceled.DeletingAt), CanceledDeletedAt: timeToModel(s.Canceled.DeletedAt),
	}
	if !next.IsZero() {
		out.CanceledNoticeAt = next.Unix()
	}
	return out
}

// CanceledOrganizationsToEntity are rows as they are worked on.
func CanceledOrganizationsToEntity(rows []model.CanceledOrganization) []entity.CanceledOrganization {
	out := make([]entity.CanceledOrganization, len(rows))
	for i, r := range rows {
		out[i] = entity.CanceledOrganization{ID: r.ID, Name: r.Name, EndedAt: r.EndedAt, ToldOf: timeToEntity(r.ToldOf), DeletesAt: timeToEntity(r.DeletesAt), WouldDeleteAt: timeToEntity(r.WouldDeleteAt), ConfirmedAt: timeToEntity(r.ConfirmedAt), DeletedAt: timeToEntity(r.DeletedAt)}
	}
	return out
}

// ContentsToEntity is what the server counted, by the names of its tables.
func ContentsToEntity(counts map[string]int64) entity.Contents {
	var out entity.Contents
	for name, n := range counts {
		switch name {
		case "workspaces":
			out.Workspaces = n
		case "tasks":
			out.Tasks = n
		case "files":
			out.Files = n
		default:
			out.Others += n
		}
	}
	return out
}

// ContentsToView is c as an admin sees it.
func ContentsToView(c entity.Contents) view.ContentsResponse {
	return view.ContentsResponse{Workspaces: c.Workspaces, Tasks: c.Tasks, Files: c.Files, Others: c.Others}
}

// OrganizationIDToEntity is an id as a path has it; 0 for none.
func OrganizationIDToEntity(id string) int64 { return monoflake.IDFromBase62(id).Int64() }

// CanceledToView is the canceled organizations as an admin sees them.
func CanceledToView(p entity.CanceledPlan) view.CanceledResponse {
	out := view.CanceledResponse{Count: p.Count, Deletes: p.Deletes, Organizations: make([]view.CanceledOrganization, len(p.Organizations))}
	for i, o := range p.Organizations {
		out.Organizations[i] = view.CanceledOrganization{ID: IDToView(o.ID), Name: o.Name, Admins: append([]string{}, o.Admins...), EndedAt: o.EndedAt, DeletesAt: timeToModel(o.DeletesAt), WouldDeleteAt: timeToModel(o.WouldDeleteAt), Confirmed: !o.ConfirmedAt.IsZero(), DeletedAt: timeToModel(o.DeletedAt)}
	}
	return out
}
