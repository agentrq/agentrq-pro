// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/agentrq/agentrq-pro/imports/internal/model"
	"github.com/agentrq/agentrq-pro/imports/internal/repository"
	"github.com/agentrq/agentrq/backend/addon"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const owner = int64(7)

var (
	t0      = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	errDown = errors.New("database down")
	export  = []byte(`{"version":1,"workspaces":[]}`)
	counts  = addon.AccountImport{Workspaces: 2, Tasks: 3, Messages: 4, Memories: 1, Presets: 1, PanoDocs: 1, Settings: 1,
		Unchanged: 5, Skipped: []string{`task "Fix" is left out: another account holds its id`}}
)

// gz is b gzipped, as Export my data downloads it.
func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// repo is the add-on's repository on SQLite, with a failure to inject per
// method.
type repo struct {
	Repository
	db   *gorm.DB
	mu   sync.Mutex
	fail map[string]error
	// active is what the next ActiveJobIDs answers, before the real ones:
	// a read made before another upload's row was written.
	active [][]int64
	// claimed is what ClaimJob answers, in place of the real one.
	claimed func() (model.Job, bool, error)
}

func (r *repo) err(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fail[name]
}

func (r *repo) failOn(name string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail[name] = err
}

func (r *repo) CreateJob(ctx context.Context, j model.Job) error {
	if err := r.err("CreateJob"); err != nil {
		return err
	}
	return r.Repository.CreateJob(ctx, j)
}

func (r *repo) DeleteJob(ctx context.Context, id int64) error {
	if err := r.err("DeleteJob"); err != nil {
		return err
	}
	return r.Repository.DeleteJob(ctx, id)
}

func (r *repo) ActiveJobIDs(ctx context.Context, userID int64) ([]int64, error) {
	r.mu.Lock()
	if len(r.active) > 0 {
		ids := r.active[0]
		r.active = r.active[1:]
		r.mu.Unlock()
		return ids, nil
	}
	r.mu.Unlock()
	if err := r.err("ActiveJobIDs"); err != nil {
		return nil, err
	}
	return r.Repository.ActiveJobIDs(ctx, userID)
}

func (r *repo) JobTimesSince(ctx context.Context, userID int64, since time.Time) ([]time.Time, error) {
	if err := r.err("JobTimesSince"); err != nil {
		return nil, err
	}
	return r.Repository.JobTimesSince(ctx, userID, since)
}

func (r *repo) ClaimJob(ctx context.Context, now, staleBefore time.Time) (model.Job, bool, error) {
	r.mu.Lock()
	claimed := r.claimed
	r.mu.Unlock()
	if claimed != nil {
		return claimed()
	}
	return r.Repository.ClaimJob(ctx, now, staleBefore)
}

func (r *repo) FinishJob(ctx context.Context, id int64, attempts int, status int16, result string, now time.Time) (bool, error) {
	if err := r.err("FinishJob"); err != nil {
		return false, err
	}
	return r.Repository.FinishJob(ctx, id, attempts, status, result, now)
}

func (r *repo) RequeueJob(ctx context.Context, id int64, attempts int, now time.Time) (bool, error) {
	if err := r.err("RequeueJob"); err != nil {
		return false, err
	}
	return r.Repository.RequeueJob(ctx, id, attempts, now)
}

func (r *repo) HeartbeatJob(ctx context.Context, id int64, attempts int, now time.Time) error {
	if err := r.err("HeartbeatJob"); err != nil {
		return err
	}
	return r.Repository.HeartbeatJob(ctx, id, attempts, now)
}

func (r *repo) job(t *testing.T, id int64) model.Job {
	t.Helper()
	var j model.Job
	if err := r.db.Where("id = ?", id).Take(&j).Error; err != nil {
		t.Fatal(err)
	}
	return j
}

func (r *repo) jobs(t *testing.T) []model.Job {
	t.Helper()
	var js []model.Job
	if err := r.db.Order("id").Find(&js).Error; err != nil {
		t.Fatal(err)
	}
	return js
}

// mail is an email the server was asked to send.
type mail struct {
	userID        int64
	subject, body string
}

// server is a fake of what the host gives the add-on: its check and import
// answer with the errors set, and it records mail and counts.
type server struct {
	mu        sync.Mutex
	nextID    int64
	checkErr  error
	importErr []error // one per import, then nil
	imported  [][]byte
	keys      []string
	mails     []mail
	mailErr   error
	counted   []addon.Count
	// importing, when set, is called as an import starts.
	importing func(ctx context.Context)
}

func (s *server) host() addon.Host {
	return addon.Host{
		NextID: func() int64 {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.nextID++
			return s.nextID
		},
		CheckAccountImport: func(_ context.Context, userID int64, file []byte) (addon.AccountImport, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.checkErr != nil {
				return addon.AccountImport{}, s.checkErr
			}
			return counts, nil
		},
		ImportAccount: func(ctx context.Context, userID int64, key string, file []byte) (addon.AccountImport, error) {
			s.mu.Lock()
			importing := s.importing
			s.mu.Unlock()
			if importing != nil {
				importing(ctx)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.imported = append(s.imported, file)
			s.keys = append(s.keys, key)
			if len(s.importErr) > 0 {
				err := s.importErr[0]
				s.importErr = s.importErr[1:]
				if err != nil {
					return addon.AccountImport{}, err
				}
			}
			return counts, nil
		},
		Email: func(_ context.Context, userID int64, subject, body string) error {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.mails = append(s.mails, mail{userID, subject, body})
			return s.mailErr
		},
		Count: func(_ context.Context, c addon.Count) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.counted = append(s.counted, c)
		},
	}
}

func (s *server) actions() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.counted))
	for i, c := range s.counted {
		out[i] = c.Action + "/" + c.Actor
	}
	return out
}

func (s *server) sent() []mail {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]mail(nil), s.mails...)
}

// clock is a settable time.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// rig is a controller on SQLite and a fake server.
type rig struct {
	*controller
	repo   *repo
	server *server
	clock  *clock
}

func newRig(t *testing.T, s Settings) *rig {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Job{}); err != nil {
		t.Fatal(err)
	}
	r := &repo{Repository: repository.New(func(context.Context) *gorm.DB { return db }), db: db, fail: map[string]error{}}
	srv := &server{}
	clk := &clock{t: t0}
	c := New(Params{Repository: r, Host: srv.host(), Settings: s, Now: clk.now}).(*controller)
	return &rig{controller: c, repo: r, server: srv, clock: clk}
}
