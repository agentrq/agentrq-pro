// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/agentrq/agentrq/backend/addon"

	"github.com/agentrq/agentrq-pro/internal/accountdata"
	"github.com/agentrq/agentrq-pro/internal/accountdata/accountdatatest"
	"github.com/agentrq/agentrq-pro/teams/teamentity"
	"github.com/agentrq/agentrq-pro/teams/teammodel"
)

// Alice exports; Bob is in the team; Carol left it, and Gone has no account
// any more.
const (
	alice, bob, carol, gone = int64(7), int64(8), int64(9), int64(10)
	core                    = int64(1)
)

var (
	errDown = errors.New("down")
	now     = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
)

// store is what the database has; the step named fails fails.
type store struct {
	rows  teammodel.TeamRows
	fails string
	asked [2]int64
	acts  []teammodel.TeamManagementActivity
	kept  []teammodel.ImportedWorkspace
}

func (s *store) step(name string) error {
	if s.fails == name {
		return errDown
	}
	return nil
}

func (s *store) GetTeamMember(_ context.Context, teamID, userID int64) (teammodel.TeamMember, error) {
	if teamID != core || userID != alice {
		return teammodel.TeamMember{}, addon.ErrNotFound
	}
	return teammodel.TeamMember{UserID: userID}, nil
}
func (s *store) TeamRows(_ context.Context, teamID, accountID int64, _ time.Time) (teammodel.TeamRows, error) {
	s.asked = [2]int64{teamID, accountID}
	return s.rows, s.step("read")
}
func (s *store) RecordExport(_ context.Context, act teammodel.TeamManagementActivity) error {
	s.acts = append(s.acts, act)
	return s.step("record")
}
func (s *store) AccountTeams(context.Context, int64) ([]teammodel.Team, error) {
	return []teammodel.Team{{ID: core, Name: "core"}}, s.step("teams")
}
func (s *store) KeepImportedWorkspaces(_ context.Context, rows []teammodel.ImportedWorkspace) error {
	s.kept = rows
	return s.step("keep")
}

func having() *store {
	return &store{rows: teammodel.TeamRows{
		Team:    teammodel.Team{ID: core, Name: "core"},
		Members: []teammodel.TeamMember{{UserID: alice, CreatedAt: now}, {UserID: bob, CreatedAt: now}, {UserID: gone}},
		Shares:  []teammodel.WorkspaceShare{{ID: 1, WorkspaceID: 100, UserID: alice}, {ID: 2, WorkspaceID: 200, UserID: carol}, {ID: 3, WorkspaceID: 300, UserID: gone}},
		Docs:    []teammodel.PanoDocShare{{ID: 4, DocID: 30, UserID: bob}, {ID: 5, DocID: 31, UserID: gone}},
		Skills:  []teammodel.TeamSkill{{ID: 20, Name: "deploy"}, {ID: 21, Name: "lost"}, {ID: 22, Name: "deleted"}, {ID: 23, Name: "lint"}},
	}}
}

// controller is one over s, whose files reads each skill's files.
func controller(s *store, files func(id int64) ([]addon.SkillFile, error), parts func(w addon.DataFileWriter) ([]teamentity.TeamDataPart, error)) *Controller {
	return New(Params{
		Reader: s, Now: func() time.Time { return now }, NextID: func() int64 { return 1000 },
		Users: func(_ context.Context, ids []int64) (map[int64]addon.User, error) {
			out := map[int64]addon.User{}
			for _, u := range []addon.User{{ID: alice, Name: "Alice", Email: "alice@x.io"}, {ID: bob, Email: "bob@x.io"}, {ID: carol, Name: "Carol", Email: "carol@x.io"}} {
				if slices.Contains(ids, u.ID) {
					out[u.ID] = u
				}
			}
			return out, s.step("users")
		},
		SkillFiles: func(_ context.Context, id int64) ([]addon.SkillFile, error) { return files(id) },
		Parts: func(_ context.Context, _ int64, w addon.DataFileWriter) ([]teamentity.TeamDataPart, error) {
			return parts(w)
		},
	})
}

func aSkill(id int64) ([]addon.SkillFile, error) {
	switch id {
	case 21:
		return nil, fmt.Errorf("load: %w", fs.ErrNotExist)
	case 22:
		return nil, nil
	}
	return []addon.SkillFile{{Path: "SKILL.md", Content: []byte(fmt.Sprint("skill ", id))}}, nil
}

func projects(w addon.DataFileWriter) ([]teamentity.TeamDataPart, error) {
	return []teamentity.TeamDataPart{{Projects: 2, Issues: 5, People: map[int64]string{alice: "Alice", 40: "Dave, before"}}, {Missing: "No boards."}}, w.Add("projects", 1, 2)
}

// A team's file has the addresses of its members alone, names whoever left, and
// has not even the id of one who is gone.
func TestExport(t *testing.T) {
	s, f := having(), &accountdatatest.File{}
	wrote, err := controller(s, aSkill, projects).Export(t.Context(), alice, core, f)
	if err != nil {
		t.Fatal(err)
	}
	if want := (teamentity.TeamDataExported{Projects: 2, Issues: 5, Addresses: 2, SkillsLost: []string{"lost"}, Missing: []string{"No boards."}}); !reflect.DeepEqual(wrote, want) || s.asked != [2]int64{core, alice} {
		t.Errorf("wrote %+v of %v, want %+v", wrote, s.asked, want)
	}
	type person struct{ ID, Name, Email string }
	var got struct {
		ExportedBy       string
		Members, People  []person
		SharedWorkspaces []struct{ Owner string }
		SharedPanoDocs   []struct{ Owner string }
		Skills           []struct {
			Name  string
			Files map[string]string
		}
	}
	if err := json.Unmarshal([]byte(f.Data()), &got); err != nil {
		t.Fatal(err)
	}
	id := accountdata.FormatID
	if got.ExportedBy != id(alice) || !slices.Equal(got.Members, []person{{id(alice), "Alice", "alice@x.io"}, {id(bob), "", "bob@x.io"}}) || !slices.Equal(got.People, []person{{id(carol), "Carol", ""}, {id(40), "Dave, before", ""}}) {
		t.Errorf("the people are %+v and %+v, exported by %s", got.Members, got.People, got.ExportedBy)
	}
	if w, d := got.SharedWorkspaces, got.SharedPanoDocs; w[0].Owner != id(alice) || w[1].Owner != id(carol) || w[2].Owner != "" || d[0].Owner != id(bob) || d[1].Owner != "" {
		t.Errorf("the workspaces are %+v, the docs %+v", w, d)
	}
	if len(got.Skills) != 2 || got.Skills[0].Files["SKILL.md"] != "skill 20" || got.Skills[1].Name != "lint" {
		t.Errorf("the skills are %+v", got.Skills)
	}
	if strings.Contains(f.Data(), "carol@x.io") || strings.Contains(f.Data(), `"`+id(gone)+`"`) {
		t.Errorf("the file has the address of who left, or the id of who is gone: %s", f.Data())
	}
	if len(s.acts) != 1 || s.acts[0].ActorUserID != alice || s.acts[0].TeamID != core || s.acts[0].Details != `{"addresses":"2","issues":"5","projects":"2"}` {
		t.Errorf("recorded %+v", s.acts)
	}
}

// A file saved again while it is read is read again.
func TestExportReadsASkillSavedMeanwhile(t *testing.T) {
	tried := map[int64]int{}
	wrote, err := controller(having(), func(id int64) ([]addon.SkillFile, error) {
		if tried[id]++; tried[id] == 1 {
			return nil, fs.ErrNotExist
		}
		return aSkill(20)
	}, projects).Export(t.Context(), alice, core, &accountdatatest.File{})
	if err != nil || len(wrote.SkillsLost) != 0 {
		t.Errorf("lost %v, %v", wrote.SkillsLost, err)
	}
}

// Whatever fails, there is no file, nor a record that says so.
func TestExportFails(t *testing.T) {
	for _, step := range []string{"read", "users", "record"} {
		s := having()
		s.fails = step
		if _, err := controller(s, aSkill, projects).Export(t.Context(), alice, core, &accountdatatest.File{}); !errors.Is(err, errDown) {
			t.Errorf("%s failing: %v", step, err)
		}
	}
	for name, c := range map[string]struct {
		files func(int64) ([]addon.SkillFile, error)
		parts func(addon.DataFileWriter) ([]teamentity.TeamDataPart, error)
		file  accountdatatest.File
	}{
		"a store that is away": {files: func(int64) ([]addon.SkillFile, error) { return nil, errDown }, parts: projects},
		"another add-on":       {files: aSkill, parts: func(addon.DataFileWriter) ([]teamentity.TeamDataPart, error) { return nil, errDown }},
		"writing the team":     {files: aSkill, parts: projects, file: accountdatatest.File{Failing: "team", Fails: errDown}},
		"writing the people":   {files: aSkill, parts: projects, file: accountdatatest.File{Failing: "people", Fails: errDown}},
	} {
		s := having()
		if _, err := controller(s, c.files, c.parts).Export(t.Context(), alice, core, &c.file); !errors.Is(err, errDown) || len(s.acts) != 0 {
			t.Errorf("%s failing: %v, recorded %v", name, err, s.acts)
		}
	}
	// Writing a skill, once the list has begun.
	s := having()
	if _, err := controller(s, aSkill, projects).Export(t.Context(), alice, core, &noSkill{}); !errors.Is(err, errDown) || len(s.acts) != 0 {
		t.Errorf("writing a skill failing: %v, recorded %v", err, s.acts)
	}
}

// noSkill takes everything but a skill.
type noSkill struct{ accountdatatest.File }

func (f *noSkill) Add(list string, records ...any) error {
	if list == "skills" && len(records) > 0 {
		return errDown
	}
	return f.File.Add(list, records...)
}

func TestMayExport(t *testing.T) {
	c := controller(having(), nil, nil)
	if err := c.MayExport(t.Context(), alice, core); err != nil {
		t.Errorf("a member: %v", err)
	}
	if err := c.MayExport(t.Context(), bob, core); !errors.Is(err, addon.ErrNotFound) {
		t.Errorf("somebody else: %v", err)
	}
}

// The account's file names its teams, and an import of it says that each has a
// file of its own, and keeps what the workspaces were called.
func TestAccount(t *testing.T) {
	s := having()
	c := controller(s, nil, nil)
	if d, err := c.ExportAccount(t.Context(), alice); err != nil || !reflect.DeepEqual(d.Teams, []teamentity.AccountTeam{{ID: core, Name: "core"}}) {
		t.Errorf("exported %+v, %v", d, err)
	}
	in := teamentity.AccountDataImport{AccountID: alice, Workspaces: map[int64]int64{10: 100}}
	if r := c.CheckAccount(in); !reflect.DeepEqual(r, addon.AccountDataResult{}) {
		t.Errorf("with no team it says %+v", r)
	}
	for want, teams := range map[string][]string{"1 team is in this file only by name: \"core\". Each has": {"core"}, "2 teams are in this file only by name: \"core\", \"ops\". Each has": {"core", "ops"}} {
		in.Teams = teams
		if r := c.CheckAccount(in); len(r.Notes) != 1 || !strings.HasPrefix(r.Notes[0].Text, want) || !strings.Contains(r.Notes[0].Text, teamentity.ImportOrder) || r.Skipped != nil {
			t.Errorf("of %v it says %+v", teams, r)
		}
	}
	if r, err := c.ImportAccount(t.Context(), s, in); err != nil || !reflect.DeepEqual(r, c.CheckAccount(in)) || !slices.Equal(s.kept, []teammodel.ImportedWorkspace{{UserID: alice, FileWorkspaceID: 10, WorkspaceID: 100}}) {
		t.Errorf("imported %+v, %v, kept %v", r, err, s.kept)
	}
	s.fails = "keep"
	if _, err := c.ImportAccount(t.Context(), s, in); !errors.Is(err, errDown) {
		t.Errorf("with no database: %v", err)
	}
	s.fails = "teams"
	if _, err := c.ExportAccount(t.Context(), alice); !errors.Is(err, errDown) {
		t.Errorf("an export with no database: %v", err)
	}
}
