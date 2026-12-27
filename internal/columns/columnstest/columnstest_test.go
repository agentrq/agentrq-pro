// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package columnstest

import (
	"runtime"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestStarred(t *testing.T) {
	for sql, want := range map[string]bool{
		"SELECT * FROM `things`":                        true,
		"select distinct * from things":                 true,
		"SELECT things.* FROM things":                   true,
		"SELECT `things`.*, 1 FROM things":              true,
		"SELECT t . id, u.* FROM t, u":                  true,
		"DELETE FROM things RETURNING *":                true,
		"INSERT INTO t (a) VALUES (1) RETURNING *":      true,
		"SELECT id FROM (SELECT * FROM things) AS t":    true,
		"SELECT `id`,* FROM things":                     true,
		"SELECT id, *, name FROM things":                true,
		"DELETE FROM things RETURNING id, *":            true,
		"SELECT id, count(*) FROM things":               false,
		"SELECT count(*) FROM things":                   false,
		"SELECT id, name FROM things":                   false,
		"SELECT id FROM things WHERE name = 'a.*'":      false,
		"SELECT id FROM things WHERE name = 'it''s .*'": false,
		"SELECT price * 2 FROM things":                  false,
		"UPDATE things SET n = n * 2 RETURNING n":       false,
	} {
		if got := Starred(sql); got != want {
			t.Errorf("Starred(%q) = %v, want %v", sql, got, want)
		}
	}
}

type thing struct {
	ID   int64
	Name string
}

func quiet() *gorm.Config { return &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)} }

func TestOpen(t *testing.T) {
	db, err := Open(sqlite.Open(":memory:"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	if !db.QueryFields {
		t.Error("GORM does not name the columns")
	}
	if err := db.AutoMigrate(&thing{}); err != nil {
		t.Fatal(err)
	}
	// A test's own statement may answer *.
	var rows []thing
	if err := db.Raw("SELECT * FROM things").Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
}

func TestOpenFails(t *testing.T) {
	if _, err := Open(sqlite.Open("/no/such/folder/db"), quiet()); err == nil {
		t.Error("no error for a database that cannot open")
	}
}

// Every way GORM sends a statement is checked.
func TestAnAddOnsStarredStatementPanics(t *testing.T) {
	db, err := open(sqlite.Open(":memory:"), func() bool { return true }, quiet())
	if err != nil {
		t.Fatal(err)
	}
	db.QueryFields = false
	if err := db.Exec("CREATE TABLE things (id integer PRIMARY KEY, name text)").Error; err != nil {
		t.Fatal(err)
	}
	var rows []thing
	var row thing
	for name, run := range map[string]func(){
		"query":  func() { db.Raw("SELECT things.* FROM things").Find(&rows) },
		"scan":   func() { db.Table("things").Scan(&rows) },
		"row":    func() { db.Table("things").Row() },
		"raw":    func() { db.Exec("SELECT * FROM things") },
		"create": func() { db.Clauses(returning).Create(&thing{Name: "a"}) },
		"update": func() { db.Model(&row).Clauses(returning).Where("id = ?", 1).Update("name", "b") },
		"delete": func() { db.Clauses(returning).Where("id = ?", 1).Delete(&thing{}) },
	} {
		func() {
			defer func() {
				if said, _ := recover().(string); !strings.Contains(said, "answers every column") {
					t.Errorf("%s: recovered %q", name, said)
				}
			}()
			run()
		}()
	}
}

func TestOfAnAddOn(t *testing.T) {
	frame := func(function, file string) runtime.Frame { return runtime.Frame{Function: function, File: file} }
	gorms := frame("gorm.io/gorm.(*DB).Find", "finisher_api.go")
	ours := frame(guard+"open.func1", "columnstest.go")
	for name, c := range map[string]struct {
		stack []runtime.Frame
		want  bool
	}{
		"an add-on's":         {[]runtime.Frame{ours, gorms, frame(addOns+"teams/teamrepo.(*Repo).List", "skill.go")}, true},
		"a test's":            {[]runtime.Frame{ours, gorms, frame(addOns+"teams/teamrepo.TestList", "skill_test.go")}, false},
		"a test helper's":     {[]runtime.Frame{frame(addOns+"teams/teamtest.Seed", "teamtest.go"), frame(addOns+"teams.Build", "teams.go")}, false},
		"the server's":        {[]runtime.Frame{gorms, frame(server+"backend/addon.Do", "addon.go"), frame(addOns+"teams.Build", "teams.go")}, false},
		"nobody's of the two": {[]runtime.Frame{gorms}, false},
	} {
		if got := ofAnAddOn(c.stack); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if calledByAnAddOn() {
		t.Error("a test's call is taken for an add-on's")
	}
}
