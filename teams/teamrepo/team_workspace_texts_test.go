// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamrepo

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/agentrq/agentrq-pro/teams/teammodel"
	"github.com/agentrq/agentrq/backend/addon"
)

// setTexts gives a team workspace its mission and note.
func setTexts(t *testing.T, db *gorm.DB, id int64, mission, note string) {
	t.Helper()
	if err := db.Model(&teammodel.TeamWorkspace{}).Where("id = ?", id).
		Updates(map[string]any{"mission": mission, "self_learning_loop_note": note}).Error; err != nil {
		t.Fatal(err)
	}
}

// inUse names the team workspaces marked in use, for the mission and the note.
func inUse(rows []TeamWorkspaceTexts) (mission, note int64) {
	for _, r := range rows {
		if r.MissionInUse {
			mission = r.TeamWorkspaceID
		}
		if r.SelfLearningLoopNoteInUse {
			note = r.TeamWorkspaceID
		}
	}
	return mission, note
}

// The oldest team workspace whose share uses its text, and whose text is not
// blank, is the one in use, for the mission and the note apart.
func TestTheTeamTextsAWorkspaceGets(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedTeamSkills(t, db)
		ctx := context.Background()
		// Bob's 200 is in backend (50); Bob joins team 2 and shares it into
		// infra (60) as well.
		db.Create(&teammodel.TeamMember{ID: 4, TeamID: 2, UserID: tsBob, CreatedAt: teamT0})
		db.Create(&teammodel.WorkspaceShare{ID: 6, TeamID: 2, WorkspaceID: 200, UserID: tsBob, TeamWorkspaceID: tsInfra})
		setTexts(t, db, tsBackend, "Ship the API.", "  ")
		setTexts(t, db, tsInfra, "Run the infra.", "Note what you learned.")

		rows, err := r.ListWorkspaceTeamTexts(ctx, 200)
		if err != nil || len(rows) != 2 || rows[0].TeamWorkspaceID != tsBackend || rows[0].TeamName != "core" || rows[0].Name != "backend" ||
			rows[0].Mission != "Ship the API." || rows[1].SelfLearningLoopNote != "Note what you learned." {
			t.Fatalf("200's team texts are %+v (%v), want backend then infra", rows, err)
		}
		if m, n := inUse(rows); m != tsBackend || n != tsInfra {
			t.Errorf("in use: mission %d, note %d; want backend's mission and infra's note, backend's being blank", m, n)
		}

		// Keeping its own mission in backend passes it on to infra.
		db.Model(&teammodel.WorkspaceShare{}).Where("id = 2").Update("own_mission", true)
		rows, _ = r.ListWorkspaceTeamTexts(ctx, 200)
		if m, _ := inUse(rows); m != tsInfra || !rows[0].OwnMission || rows[1].OwnMission {
			t.Errorf("with backend's share keeping its own, the mission in use is %d (%+v), want infra's", m, rows)
		}
		db.Model(&teammodel.WorkspaceShare{}).Where("id = 6").Updates(map[string]any{"own_mission": true, "own_self_learning_note": true})
		rows, _ = r.ListWorkspaceTeamTexts(ctx, 200)
		if m, n := inUse(rows); m != 0 || n != 0 {
			t.Errorf("keeping its own everywhere, %d and %d are in use, want none", m, n)
		}

		// An archived workspace, or one shared into no team, gets none.
		if rows, err := r.ListWorkspaceTeamTexts(ctx, 104); err != nil || len(rows) != 0 {
			t.Errorf("an archived workspace gets %+v (%v)", rows, err)
		}
		// A team workspace that never had texts reads them empty.
		if rows, err := r.ListWorkspaceTeamTexts(ctx, 201); err != nil || len(rows) != 1 || rows[0].Mission != "" || rows[0].MissionInUse {
			t.Errorf("Bob's 201 gets %+v (%v), want docs' empty texts, not in use", rows, err)
		}

		failTeamStatement(t, db, "row", "sh", 0)
		if _, err := r.ListWorkspaceTeamTexts(ctx, 200); !errors.Is(err, errTeamDB) {
			t.Errorf("a failed read answered %v", err)
		}
	})
}

// The first share of a name creates its team workspace with the sharer's
// texts, which a later share leaves alone; a share switching to its own
// mission or note is a share change, recorded and read back.
func TestASharesTeamTextsAndItsChoice(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		ctx := context.Background()
		db.Create([]Workspace{{ID: 100, UserID: 10}, {ID: 200, UserID: 11}})
		db.Create(&teammodel.TeamMember{ID: 3, TeamID: 1, UserID: 11})
		share := func(id, workspace, user int64) teammodel.WorkspaceShare {
			return teammodel.WorkspaceShare{ID: id, TeamID: 1, WorkspaceID: workspace, UserID: user, CreatedAt: teamT0, UpdatedAt: teamT0}
		}
		named := func(mission string) teammodel.TeamWorkspace {
			return teammodel.TeamWorkspace{ID: act().ID, Name: "api", NameKey: "api", Version: 1, CreatedAt: teamT0, UpdatedAt: teamT0, Mission: mission, SelfLearningLoopNote: mission + " note"}
		}
		first := named("Alice's")
		_, v, err := r.SetWorkspaceShare(ctx, share(1, 100, 10), first, testIDs, 1, act())
		if err != nil {
			t.Fatal(err)
		}
		if _, v, err = r.SetWorkspaceShare(ctx, share(2, 200, 11), named("Bob's"), testIDs, v, act()); err != nil {
			t.Fatal(err)
		}
		var tw teammodel.TeamWorkspace
		db.First(&tw, first.ID)
		if tw.Mission != "Alice's" || tw.SelfLearningLoopNote != "Alice's note" {
			t.Errorf("the team workspace holds %q and %q, want the first sharer's", tw.Mission, tw.SelfLearningLoopNote)
		}

		// A share keeping its own texts seeds none into the team workspace it creates.
		db.Create(&Workspace{ID: 300, UserID: 10, Name: "web"})
		private := share(4, 300, 10)
		private.OwnMission, private.OwnSelfLearningNote = true, true
		web := named("Alice's private")
		web.Name, web.NameKey = "web", "web"
		if _, v, err = r.SetWorkspaceShare(ctx, private, web, testIDs, v, act()); err != nil {
			t.Fatal(err)
		}
		var seeded teammodel.TeamWorkspace
		if err := db.First(&seeded, web.ID).Error; err != nil || seeded.Mission != "" || seeded.SelfLearningLoopNote != "" {
			t.Errorf("a share keeping its own seeded %+v (%v)", seeded, err)
		}

		own := share(3, 200, 11)
		own.OwnMission = true
		s, _, err := r.SetWorkspaceShare(ctx, own, named("x"), testIDs, v, act())
		if err != nil || !s.OwnMission || s.OwnSelfLearningNote || lastActivity(db, 1) != "workspace.shareChanged 11 ws:200 {}" {
			t.Errorf("keeping its own mission answered %+v (%v), recorded %q", s, err, lastActivity(db, 1))
		}
	})
}

// A workspace uses the mission, and the note, of one team at most: a new
// share into a second team keeps its own where the first team's is in use,
// and turning one on there is refused until the first team's is off. Other
// workspaces of the same owner are free to use the second team's.
func TestAWorkspaceUsesOneTeamsTexts(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedTeamSkills(t, db)
		ctx := context.Background()
		db.Create(&teammodel.TeamMember{ID: 4, TeamID: 2, UserID: tsBob, CreatedAt: teamT0})
		ops := func(id, workspace int64) teammodel.WorkspaceShare {
			return teammodel.WorkspaceShare{ID: id, TeamID: 2, WorkspaceID: workspace, UserID: tsBob, CreatedAt: teamT0, UpdatedAt: teamT0}
		}
		infra := teammodel.TeamWorkspace{Name: "infra", NameKey: "infra"}

		// 200 uses backend's (team 1) texts, so its share into ops keeps its
		// own, and is recorded so.
		asked := act()
		asked.Details = `{"teamMission":"on","teamSelfLearningNote":"on","workspaceName":"backend"}`
		s, v, err := r.SetWorkspaceShare(ctx, ops(6, 200), infra, testIDs, 1, asked)
		if err != nil || !s.OwnMission || !s.OwnSelfLearningNote {
			t.Fatalf("sharing 200 into ops answered %+v (%v), want its own texts kept", s, err)
		}
		var logged teammodel.TeamManagementActivity
		db.First(&logged, asked.ID)
		if logged.Details != `{"teamMission":"off","teamSelfLearningNote":"off","workspaceName":"backend"}` {
			t.Errorf("the share recorded %s", logged.Details)
		}
		// A change leaving the texts out keeps them as stored.
		keep := ops(6, 200)
		keep.HideTasks, keep.KeepMission, keep.KeepSelfLearningNote = true, true, true
		if s, v, err = r.SetWorkspaceShare(ctx, keep, infra, testIDs, v, act()); err != nil || !s.HideTasks || !s.OwnMission || !s.OwnSelfLearningNote {
			t.Fatalf("holding 200's tasks back from ops answered %+v (%v), want its own texts kept", s, err)
		}
		// 201 is in team 1's docs too, but keeps its own note there: ops' note is free.
		db.Model(&teammodel.WorkspaceShare{}).Where("id = 3").Update("own_self_learning_note", true)
		if s, v, err = r.SetWorkspaceShare(ctx, ops(7, 201), infra, testIDs, v, act()); err != nil || !s.OwnMission || s.OwnSelfLearningNote {
			t.Fatalf("sharing 201 into ops answered %+v (%v), want ops' note only", s, err)
		}

		var in *TeamTextInUse
		on := ops(6, 200)
		on.OwnSelfLearningNote = true
		if _, _, err := r.SetWorkspaceShare(ctx, on, infra, testIDs, v, act()); !errors.As(err, &in) || in.Note || in.TeamName != "core" ||
			err.Error() != "the workspace already uses the mission of core" {
			t.Errorf("turning ops' mission on for 200 answered %v, want core's mission in use", err)
		}
		on.OwnMission, on.OwnSelfLearningNote = true, false
		if _, _, err := r.SetWorkspaceShare(ctx, on, infra, testIDs, v, act()); !errors.As(err, &in) || !in.Note ||
			err.Error() != "the workspace already uses the self-learning note of core" {
			t.Errorf("turning ops' note on for 200 answered %v, want core's note in use", err)
		}

		// Once backend's share keeps its own, ops' may be turned on.
		db.Model(&teammodel.WorkspaceShare{}).Where("id = 2").Updates(map[string]any{"own_mission": true, "own_self_learning_note": true})
		on.OwnMission = false
		if s, _, err := r.SetWorkspaceShare(ctx, on, infra, testIDs, v, act()); err != nil || s.OwnMission || s.OwnSelfLearningNote {
			t.Errorf("turning ops' texts on for 200 answered %+v (%v)", s, err)
		}

		// Reading the other teams' shares, or locking the workspace, failing
		// fails the change.
		db.Model(&teammodel.WorkspaceShare{}).Where("id = 6").Updates(map[string]any{"own_mission": true})
		for _, f := range []struct {
			kind, table string
			skip        int
		}{{"row", "addon_teams_workspace_shares", 0}, {"update", "workspaces", 0}} {
			failTeamStatement(t, db, f.kind, f.table, f.skip)
			if _, _, err := r.SetWorkspaceShare(ctx, on, infra, testIDs, v+1, act()); !errors.Is(err, errTeamDB) {
				t.Errorf("%s failing answered %v", f.kind, err)
			}
		}
	})
}

// Details naming no team texts, or not JSON, are recorded as given.
func TestTextDetailsLeaveOthersAlone(t *testing.T) {
	for _, d := range []string{"", "{}", `{"name":"api"}`, "{"} {
		if got := TextDetails(d, teammodel.WorkspaceShare{OwnMission: true}); got != d {
			t.Errorf("%q became %q", d, got)
		}
	}
}

// Details of a share say whether it uses each of the team's texts.
func TestTextDetailsSayWhichTeamTextsAreUsed(t *testing.T) {
	got := TextDetails(`{"name":"api","teamMission":"on"}`, teammodel.WorkspaceShare{OwnMission: true})
	if want := TeamActivityDetails(map[string]string{"name": "api", "teamMission": "off", "teamSelfLearningNote": "on"}); got != want {
		t.Errorf("details are %s, want %s", got, want)
	}
}

// The store's own write and read of a team workspace's texts.
func TestTheTeamTextsStore(t *testing.T) {
	forEachTeamDB(t, func(t *testing.T, db *gorm.DB, r *Repo) {
		seedTeamSkills(t, db)
		ctx := context.Background()
		db.Model(&Workspace{}).Where("id = 200").Updates(map[string]any{"description": "Bob's mission.", "self_learning_loop_note": "Bob's note."})
		db.Model(&teammodel.WorkspaceShare{}).Where("id = 2").Update("own_mission", true)

		if err := r.SaveTeamWorkspaceTexts(ctx, tsBackend, "Ship.", "Learn.", teamT0.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		tw, err := r.GetTeamWorkspace(ctx, tsBob, 1, tsBackend)
		if err != nil || tw.Mission != "Ship." || tw.SelfLearningLoopNote != "Learn." || !tw.UpdatedAt.Equal(teamT0.Add(time.Hour)) {
			t.Errorf("saved %+v (%v)", tw, err)
		}
		got, err := r.SharedTexts(ctx, tsBackend, 200)
		want := teammodel.SharedTexts{Description: "Bob's mission.", SelfLearningLoopNote: "Bob's note.", UserID: tsBob, OwnMission: true}
		if err != nil || got != want {
			t.Errorf("Bob's 200 shares %+v (%v)", got, err)
		}
		for _, ws := range []int64{201, 104} {
			if _, err := r.SharedTexts(ctx, tsBackend, ws); !errors.Is(err, addon.ErrNotFound) {
				t.Errorf("%d, not shared into backend or archived, answered %v", ws, err)
			}
		}
	})
}
