// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectrepo

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/agentrq/agentrq-pro/internal/columns/columnstest"
	"github.com/agentrq/agentrq-pro/projects/internal/projectmodel"
)

const (
	rsUser = int64(482467435371298817)
	rsOld  = int64(710000000000000001)
	rsNew  = int64(710000000000000099)
)

// A workspace's reset moves what its agent created and changed in any
// team, and its place on projects, whichever account the rows name: while
// the add-on is off, they may still name root by the id it had
// (MoveAccountID). Another workspace's rows stay.
func TestResetWorkspaceIDMovesTheAgentsRows(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "r.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(projectmodel.Models()...); err != nil {
		t.Fatal(err)
	}
	for _, r := range []any{
		&projectmodel.Project{ID: 1, TeamID: 1, Name: "a", CreatedByUserID: rsUser, CreatedByWorkspaceID: rsOld},
		&projectmodel.Project{ID: 2, TeamID: 1, Name: "b", CreatedByUserID: rsUser + 1, CreatedByWorkspaceID: rsOld + 1},
		&projectmodel.ProjectLink{ID: 1, TeamID: 1, ProjectID: 1, KeyHash: 1, UserID: rsUser, ByWorkspaceID: rsOld},
		&projectmodel.ProjectLink{ID: 2, TeamID: 1, ProjectID: 1, KeyHash: 2, UserID: rsUser + 1, ByWorkspaceID: rsOld + 1},
		&projectmodel.Issue{ID: 1, TeamID: 1, Number: 1, ProjectID: 1, Title: "a", CreatorUserID: rsUser, CreatedByWorkspaceID: rsOld},
		&projectmodel.Issue{ID: 2, TeamID: 1, Number: 2, ProjectID: 1, Title: "b", CreatorUserID: rsUser + 1, CreatedByWorkspaceID: rsOld + 1},
		&projectmodel.IssueActivity{ID: 1, TeamID: 1, IssueID: 1, ActorUserID: rsUser, ByWorkspaceID: rsOld},
		&projectmodel.IssueActivity{ID: 2, TeamID: 1, IssueID: 1, ActorUserID: rsUser + 1, ByWorkspaceID: rsOld + 1},
		&projectmodel.IssueLink{ID: 1, TeamID: 1, IssueID: 1, KeyHash: 1, AddedByUserID: rsUser, ByWorkspaceID: rsOld},
		&projectmodel.IssueLink{ID: 2, TeamID: 1, IssueID: 1, KeyHash: 2, AddedByUserID: rsUser + 1, ByWorkspaceID: rsOld + 1},
		&projectmodel.IssueBlocker{IssueID: 1, BlockerID: 2, TeamID: 1, CreatedByUserID: rsUser, CreatedByWorkspaceID: rsOld},
		&projectmodel.IssueBlocker{IssueID: 2, BlockerID: 1, TeamID: 1, CreatedByUserID: rsUser + 1, CreatedByWorkspaceID: rsOld + 1},
		&projectmodel.ProjectWorkspace{ID: 1, TeamID: 1, ProjectID: 1, WorkspaceID: rsOld, UserID: rsUser},
		&projectmodel.ProjectWorkspace{ID: 2, TeamID: 1, ProjectID: 2, WorkspaceID: rsOld + 1, UserID: rsUser + 1},
	} {
		if err := db.Create(r).Error; err != nil {
			t.Fatalf("seed %T: %v", r, err)
		}
	}
	if err := resetWorkspaceID(db, 1, rsOld, rsNew); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		model  any
		column string
	}{
		{&projectmodel.Project{}, "created_by_workspace_id"},
		{&projectmodel.ProjectLink{}, "by_workspace_id"},
		{&projectmodel.Issue{}, "created_by_workspace_id"},
		{&projectmodel.IssueActivity{}, "by_workspace_id"},
		{&projectmodel.IssueLink{}, "by_workspace_id"},
		{&projectmodel.IssueBlocker{}, "created_by_workspace_id"},
		{&projectmodel.ProjectWorkspace{}, "workspace_id"},
	} {
		var moved, kept int64
		db.Model(c.model).Where(c.column+" = ?", rsNew).Count(&moved)
		db.Model(c.model).Where(c.column+" IN ?", []int64{rsOld, rsOld + 1}).Count(&kept)
		if moved != 1 || kept != 1 {
			t.Errorf("%T: %d moved, %d kept; want the agent's one moved and another workspace's kept", c.model, moved, kept)
		}
	}
}

// A reset whose update fails is refused.
func TestResetWorkspaceIDRefusesAFailedUpdate(t *testing.T) {
	db, err := columnstest.Open(sqlite.Open("file:"+filepath.Join(t.TempDir(), "r.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := resetWorkspaceID(db, rsUser, rsOld, rsNew); err == nil {
		t.Error("a reset without its tables succeeded")
	}
}

// Every column of the projects' models naming a workspace moves with a
// reset, or a reset leaves the row behind under an id nothing has any more.
func TestResetWorkspaceIDCoversEveryColumnNamingAWorkspace(t *testing.T) {
	var found []string
	for _, m := range projectmodel.Models() {
		typ := reflect.TypeOf(m).Elem()
		for i := 0; i < typ.NumField(); i++ {
			if f := typ.Field(i).Name; strings.HasSuffix(f, "WorkspaceID") && !strings.HasSuffix(f, "TeamWorkspaceID") {
				found = append(found, typ.Name()+"."+f)
			}
		}
	}
	covered := []string{
		"Issue.CreatedByWorkspaceID", "IssueActivity.ByWorkspaceID", "IssueBlocker.CreatedByWorkspaceID", "IssueLink.ByWorkspaceID",
		"Project.CreatedByWorkspaceID", "ProjectLink.ByWorkspaceID", "ProjectWorkspace.WorkspaceID",
	}
	slices.Sort(found)
	if !slices.Equal(found, covered) {
		t.Errorf("columns naming a workspace: %v\nmoved by a reset: %v", found, covered)
	}
}
