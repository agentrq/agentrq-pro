// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package controller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mustafaturan/fq"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"

	"github.com/agentrq/agentrq-pro/webhook/internal/repository/slots"
)

func openQueueIn(place string) (fq.FileQueue, error) {
	dir := filepath.Join(place, slots.QueueDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return fq.New(fq.Params{Path: dir, Queues: Queues})
}

// server is one server's place in a shared folder, as the test drives it.
type server struct {
	t     *testing.T
	slot  *slots.Slot
	queue fq.FileQueue
	held  *held
}

// startServer takes a place in root, as a server does at its start.
func startServer(t *testing.T, root string) server {
	t.Helper()
	s, err := slots.Take(root)
	if err != nil {
		t.Fatal(err)
	}
	q, err := openQueueIn(s.Dir())
	if err != nil {
		t.Fatal(err)
	}
	h := newHeld(filepath.Join(s.Dir(), slots.HeldDir))
	if err := os.MkdirAll(h.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		q.Close(context.Background())
		s.Release()
	})
	return server{t: t, slot: s, queue: q, held: h}
}

func (s server) hold(jobs ...job) {
	s.t.Helper()
	for _, j := range jobs {
		if _, err := s.held.put(j); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s server) push(tier int, b []byte) {
	s.t.Helper()
	if err := s.queue.Push(context.Background(), uint8(tier+1), b); err != nil {
		s.t.Fatal(err)
	}
}

func (s server) queued(tier int, j job) {
	s.t.Helper()
	b, err := j.encode()
	if err != nil {
		s.t.Fatal(err)
	}
	s.push(tier, b)
}

// dies ends the server as a kill does: its place is free, nothing is moved.
func (s server) dies() {
	s.queue.Close(context.Background())
	s.slot.Release()
}

// joins has the fixture's controller take a place in root.
func (f fixture) joins(t *testing.T, root string) server {
	t.Helper()
	s := startServer(t, root)
	f.c.slot, f.c.openQueue, f.c.held = s.slot, openQueueIn, s.held
	return s
}

func testJob(id int64, due time.Time) job {
	return job{message: message{id: id, webhookID: 3}, due: due}
}

func ids(jobs []job) []int64 {
	var out []int64
	for _, j := range jobs {
		out = append(out, j.id)
	}
	slices.Sort(out)
	return out
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestAServerTakesOverWhatAGoneOneLeft(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	now := f.clock.now()
	held, waiting, both := testJob(1, now), testJob(2, now.Add(time.Hour)), testJob(3, now)
	gone.hold(held, both)
	// A write the kill cut short, and junk on a queue.
	if err := os.WriteFile(filepath.Join(gone.held.dir, "9-0-9"+heldSuffix+tmpSuffix), []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone.queued(0, both) // taken, and the queue's place not saved yet
	gone.queued(3, waiting)
	gone.push(0, []byte("junk"))

	// While it runs, nothing of it is touched.
	if got := f.c.adopt(ctx); len(got) != 0 {
		t.Fatalf("took over a running server's %v", ids(got))
	}
	if got := names(t, gone.held.dir); len(got) != 3 {
		t.Fatalf("a running server's files = %v", got)
	}
	gone.dies()
	got := f.c.adopt(ctx)
	if !slices.Equal(ids(got), []int64{1, 2, 3}) {
		t.Fatalf("took over %v", ids(got))
	}
	want := []string{heldName(held), heldName(waiting), heldName(both)}
	slices.Sort(want)
	if files := names(t, mine.held.dir); !slices.Equal(files, want) {
		t.Errorf("held %v, want %v", files, want)
	}
	if files := names(t, gone.slot.Dir()); !slices.Equal(files, []string{"lock"}) {
		t.Errorf("left %v", files)
	}
	for _, j := range got {
		if f.c.held.hold(j) {
			t.Errorf("job %d taken over is not held", j.id)
		}
	}
	if again := f.c.adopt(ctx); len(again) != 0 {
		t.Errorf("took over again %v", ids(again))
	}
}

func TestAJobHeldAlreadyIsNotTakenOverTwice(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	j := testJob(1, f.clock.now())
	mine.hold(j)
	gone.hold(j)
	gone.queued(0, j)
	gone.dies()
	if got := f.c.adopt(ctx); len(got) != 0 {
		t.Fatalf("took over %v", ids(got))
	}
	if files := names(t, gone.held.dir); len(files) != 0 {
		t.Errorf("its copy stays: %v", files)
	}
}

// A place with held files and no queue, as one half taken over is left.
func TestAPlaceWithoutAQueueIsTakenOver(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	f.joins(t, root)
	gone := startServer(t, root)
	gone.hold(testJob(1, f.clock.now()))
	gone.dies()
	queueDir := filepath.Join(gone.slot.Dir(), slots.QueueDir)
	if err := os.RemoveAll(queueDir); err != nil {
		t.Fatal(err)
	}
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{1}) {
		t.Errorf("took over %v", ids(got))
	}
	if _, err := os.Stat(queueDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a queue was made to be read: %v", err)
	}
}

// What cannot be moved stays in its place, and is taken over the next time.
func TestWhatCannotBeMovedStays(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	held, waiting := testJob(1, f.clock.now()), testJob(2, f.clock.now())
	gone.hold(held)
	gone.queued(0, waiting)
	gone.dies()
	// A folder where a file would go: neither can be written.
	blocks := []string{filepath.Join(mine.held.dir, heldName(held), "x"), filepath.Join(mine.held.dir, heldName(waiting)+tmpSuffix, "x")}
	for _, b := range blocks {
		if err := os.MkdirAll(b, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.c.adopt(ctx); len(got) != 0 {
		t.Fatalf("took over %v", ids(got))
	}
	if files := names(t, gone.held.dir); !slices.Equal(files, []string{heldName(held)}) {
		t.Errorf("held file = %v", files)
	}
	for _, b := range blocks {
		if err := os.RemoveAll(filepath.Dir(b)); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{1, 2}) {
		t.Errorf("the next time took over %v", ids(got))
	}
}

// brokenQueue gives the jobs it has, then err, and takes none back.
type brokenQueue struct {
	fq.FileQueue
	jobs [][]byte
	err  error
}

func (q *brokenQueue) Pop(context.Context, uint8) ([]byte, error) {
	if len(q.jobs) == 0 {
		return nil, q.err
	}
	b := q.jobs[0]
	q.jobs = q.jobs[1:]
	return b, nil
}

func (q *brokenQueue) Push(context.Context, uint8, []byte) error { return errDown }
func (q *brokenQueue) Close(context.Context)                     {}

// A job the folder cannot take goes back on its queue, and those behind it
// stay there.
func TestWhatTheFolderCannotTakeStaysQueued(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	first, behind, later := testJob(1, f.clock.now()), testJob(2, f.clock.now()), testJob(3, f.clock.now())
	gone.queued(0, first)
	gone.queued(0, behind)
	gone.queued(1, later)
	gone.dies()
	block := filepath.Join(mine.held.dir, heldName(first)+tmpSuffix)
	if err := os.MkdirAll(filepath.Join(block, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := f.c.adopt(ctx); len(got) != 0 {
		t.Fatalf("took over %v", ids(got))
	}
	if err := os.RemoveAll(block); err != nil {
		t.Fatal(err)
	}
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{1, 2, 3}) {
		t.Errorf("the next time took over %v", ids(got))
	}
}

// A look that a stop cuts short leaves the rest queued, for HandOver or
// another server, and says nothing of it.
func TestATakeoverAStopCutsShortLeavesTheRestQueued(t *testing.T) {
	f := setup(t)
	root := t.TempDir()
	f.joins(t, root)
	gone := startServer(t, root)
	gone.queued(0, testJob(1, f.clock.now()))
	gone.dies()
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if got := f.c.adopt(done); len(got) != 0 {
		t.Fatalf("took over %v", ids(got))
	}
	if _, said := f.c.failed.Load(gone.slot.Dir()); said {
		t.Error("a stop was logged as a failure")
	}
	if got := f.c.adopt(context.Background()); !slices.Equal(ids(got), []int64{1}) {
		t.Errorf("the next look took over %v", ids(got))
	}
}

// Nothing leaves a queue for a folder that cannot be written; held files,
// which only move, are taken over all the same.
func TestNothingLeavesAQueueForAFolderThatCannotBeWritten(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	gone.queued(0, testJob(1, f.clock.now()))
	gone.hold(testJob(2, f.clock.now()))
	gone.dies()
	// A folder where the file that tries it would go.
	block := filepath.Join(mine.held.dir, "probe"+tmpSuffix)
	if err := os.MkdirAll(filepath.Join(block, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.c.openQueue = func(string) (fq.FileQueue, error) { t.Fatal("opened the queue"); return nil, nil }
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{2}) {
		t.Fatalf("took over %v", ids(got))
	}
	if err := os.RemoveAll(block); err != nil {
		t.Fatal(err)
	}
	f.c.openQueue = openQueueIn
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{1}) {
		t.Errorf("once it can be written, took over %v", ids(got))
	}
	if _, said := f.c.failed.Load(gone.slot.Dir()); said {
		t.Error("a look that went well left the place marked")
	}
}

// unreadable fails to read one tier.
type unreadable struct {
	fq.FileQueue
	tier uint8
}

func (q unreadable) Pop(ctx context.Context, tier uint8) ([]byte, error) {
	if tier == q.tier {
		return nil, errDown
	}
	return q.FileQueue.Pop(ctx, tier)
}

// A tier that cannot be read keeps the queue, and not the tiers after it.
func TestATierThatCannotBeReadHoldsBackNoOther(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	f.joins(t, root)
	gone := startServer(t, root)
	gone.queued(0, testJob(1, f.clock.now()))
	gone.queued(2, testJob(2, f.clock.now()))
	gone.dies()
	f.c.openQueue = func(place string) (fq.FileQueue, error) {
		q, err := openQueueIn(place)
		return unreadable{q, 1}, err
	}
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{2}) {
		t.Fatalf("took over %v", ids(got))
	}
	f.c.openQueue = openQueueIn
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{1}) {
		t.Errorf("once it can be read, took over %v", ids(got))
	}
}

// A stop whose time is up still moves what is queued, where an older version
// looks.
func TestAStopOutOfTimeStillMovesWhatIsQueued(t *testing.T) {
	f := setup(t)
	root := t.TempDir()
	first := startServer(t, root)
	mine := f.joins(t, root)
	j := testJob(1, f.clock.now())
	mine.queued(2, j)
	mine.queue.Close(context.Background())
	first.dies()
	done, cancel := context.WithCancel(context.Background())
	cancel()
	f.c.HandOver(done)
	if files := names(t, filepath.Join(root, slots.HeldDir)); !slices.Equal(files, []string{heldName(j)}) {
		t.Errorf("the first place holds %v", files)
	}
}

// A queue that cannot be read is tried again at every look, and logged once.
func TestAQueueThatCannotBeReadIsLoggedOnce(t *testing.T) {
	logged := &syncBuffer{}
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	zlog.Logger = zerolog.New(logged)
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	f.joins(t, root)
	gone := startServer(t, root)
	gone.dies()
	f.c.openQueue = func(string) (fq.FileQueue, error) { return nil, errDown }
	f.c.adopt(ctx)
	f.c.adopt(ctx)
	if n := strings.Count(logged.buf.String(), "failed to take over"); n != 1 {
		t.Errorf("logged %d times", n)
	}
}

// A queue that cannot be opened, read, written or removed is kept, for the
// next time.
func TestAQueueThatFailsIsKept(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	gone.dies()
	queueDir := filepath.Join(gone.slot.Dir(), slots.QueueDir)
	kept := func(what string) {
		t.Helper()
		if _, err := os.Stat(queueDir); err != nil {
			t.Errorf("%s: the queue is gone: %v", what, err)
		}
	}

	f.c.openQueue = func(string) (fq.FileQueue, error) { return nil, errDown }
	f.c.adopt(ctx)
	kept("not opened")

	f.c.openQueue = func(string) (fq.FileQueue, error) { return &brokenQueue{err: errDown}, nil }
	f.c.adopt(ctx)
	kept("not read")

	// A job that can neither be written here nor put back is sent from
	// memory.
	j := testJob(1, f.clock.now())
	b, _ := j.encode()
	if err := os.MkdirAll(filepath.Join(mine.held.dir, heldName(j)+tmpSuffix, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.c.openQueue = func(string) (fq.FileQueue, error) { return &brokenQueue{jobs: [][]byte{b}, err: fq.ErrEmpty}, nil }
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{1}) {
		t.Errorf("a job off its queue and not written was lost: %v", ids(got))
	}
	kept("not put back")

	// The place cannot be changed, so the emptied queue stays. Root can
	// change any.
	f.c.openQueue = openQueueIn
	if os.Geteuid() != 0 {
		if err := os.Chmod(gone.slot.Dir(), 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(gone.slot.Dir(), 0o700) })
		f.c.adopt(ctx)
		kept("not removed")
	}

	// Nor is anything taken over into a folder that cannot be made.
	f.c.held = newHeld(filepath.Join(root, "lock", "held"))
	f.c.openQueue = func(string) (fq.FileQueue, error) { t.Fatal("opened"); return nil, nil }
	f.c.adopt(ctx)
}

func TestOneServerTakesOverAtATime(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	gone.hold(testJob(1, f.clock.now()))
	gone.dies()
	release, ok := mine.slot.TryGather()
	if !ok {
		t.Fatal("no lock")
	}
	defer release()
	if got := f.c.adopt(ctx); len(got) != 0 {
		t.Errorf("took over %v while another does", ids(got))
	}
}

func TestAControllerWithoutAPlaceTakesNothingOver(t *testing.T) {
	f := setup(t)
	if got := f.c.adopt(context.Background()); got != nil {
		t.Errorf("took over %v", ids(got))
	}
	f.c.HandOver(context.Background())
	f.c.resume(context.Background(), nil)
	f.c.Wait()
}

// A stopping server leaves what it has, and what gone ones left, in the
// first place, where a server alone looks: an older version too.
func TestAStoppingServerLeavesItsDeliveriesInTheFirstPlace(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	first := startServer(t, root)
	mine := f.joins(t, root)
	gone := startServer(t, root)
	now := f.clock.now()
	a, b, c := testJob(1, now), testJob(2, now), testJob(3, now)
	mine.hold(a)
	mine.queued(2, b)
	gone.hold(c)
	gone.dies()
	mine.queue.Close(ctx)

	// While a server runs on the first place, it takes them over instead.
	f.c.HandOver(ctx)
	if files := names(t, first.held.dir); len(files) != 0 {
		t.Fatalf("wrote to a running server's folder: %v", files)
	}
	first.dies()

	// While another gathers, and no time is left, they stay.
	release, ok := first.slot.TryGather()
	if !ok {
		t.Fatal("no lock")
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	f.c.HandOver(done)
	release()
	if files := names(t, first.held.dir); len(files) != 0 {
		t.Fatalf("moved %v past another's gathering", files)
	}

	f.c.HandOver(ctx)
	want := []string{heldName(a), heldName(b), heldName(c)}
	if files := names(t, first.held.dir); !slices.Equal(files, want) {
		t.Errorf("the first place holds %v, want %v", files, want)
	}
	for _, s := range []server{mine, gone} {
		if files := names(t, s.slot.Dir()); !slices.Contains(files, "lock") || slices.Contains(files, slots.HeldDir) || slices.Contains(files, slots.QueueDir) {
			t.Errorf("left in %s: %v", s.slot.Dir(), files)
		}
	}
	// And the places are free again.
	if again := startServer(t, root); again.slot.Dir() != root {
		t.Errorf("the first place is still taken: %s", again.slot.Dir())
	}
}

// Started, a server sends what a gone one left, and what one that goes later
// left, each once.
func TestAStartedServerSendsWhatGoneServersLeft(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 200)
	w := f.create(t, rcv.URL, "*")
	early, late := f.firstAttempt(t, w), f.firstAttempt(t, w)
	root := t.TempDir()
	f.joins(t, root)
	one, two := startServer(t, root), startServer(t, root)
	one.queued(0, early)
	two.hold(late)
	one.dies()

	// The look for gone servers waits until the test says.
	look := make(chan struct{})
	f.c.sleep = func(ctx context.Context, d time.Duration) bool {
		switch d {
		case sweepEvery:
			return sleepCtx(ctx, d)
		case handOverEvery:
			select {
			case <-look:
				return true
			case <-ctx.Done():
				return false
			}
		}
		return ctx.Err() == nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := f.c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	sent := func(id int64) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for f.delivery(t, id).Status == 0 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := f.delivery(t, id).Status; got != 200 {
			t.Fatalf("delivery %d = %d", id, got)
		}
	}
	sent(early.id)
	if rcv.count() != 1 {
		t.Fatalf("sent %d while a server still holds one", rcv.count())
	}
	two.dies()
	look <- struct{}{}
	sent(late.id)
	look <- struct{}{}
	cancel()
	f.c.Wait()
	if rcv.count() != 2 {
		t.Errorf("sent %d", rcv.count())
	}
}

// Held jobs are resumed in the order they are due, and stay held at a stop.
func TestJobsResumeInTheOrderTheyAreDue(t *testing.T) {
	f := setup(t)
	now := f.clock.now()
	var mu sync.Mutex
	var waits []time.Duration
	f.c.sleep = func(_ context.Context, d time.Duration) bool {
		mu.Lock()
		defer mu.Unlock()
		waits = append(waits, d)
		return false
	}
	f.c.resume(context.Background(), []job{testJob(1, now.Add(time.Hour)), testJob(2, now.Add(time.Minute))})
	f.c.Wait()
	if !slices.Equal(waits, []time.Duration{time.Minute}) {
		t.Errorf("waited %v", waits)
	}
}

// A held file that cannot be read may be a whole job: it is kept, and taken
// over once it can be read.
func TestAHeldFileThatCannotBeReadIsKept(t *testing.T) {
	f, ctx := setup(t), context.Background()
	root := t.TempDir()
	mine := f.joins(t, root)
	gone := startServer(t, root)
	readable, unreadable := testJob(1, f.clock.now()), testJob(2, f.clock.now())
	gone.hold(readable)
	gone.dies()
	// A link to itself: reading it fails for root too.
	path := filepath.Join(gone.held.dir, heldName(unreadable))
	if err := os.Symlink(path, path); err != nil {
		t.Fatal(err)
	}
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{1}) {
		t.Fatalf("took over %v", ids(got))
	}
	if files := names(t, gone.held.dir); !slices.Equal(files, []string{heldName(unreadable)}) {
		t.Fatalf("left %v", files)
	}
	enc, err := unreadable.encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, enc, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := f.c.adopt(ctx); !slices.Equal(ids(got), []int64{2}) {
		t.Errorf("the next time took over %v", ids(got))
	}
	if files := names(t, mine.held.dir); !slices.Equal(files, []string{heldName(readable), heldName(unreadable)}) {
		t.Errorf("held %v", files)
	}
}

// A queue that cannot be looked for is not taken for none.
func TestAQueueThatCannotBeLookedForIsReported(t *testing.T) {
	f, ctx := setup(t), context.Background()
	place := t.TempDir()
	queue := filepath.Join(place, slots.QueueDir)
	if err := os.Symlink(queue, queue); err != nil {
		t.Fatal(err)
	}
	f.c.openQueue = openQueueIn
	if _, err := f.c.takeQueued(ctx, newHeld(t.TempDir()), place); err == nil {
		t.Error("no error")
	}
}

// A start says a held file it cannot read, keeps it, and goes on.
func TestAStartKeepsAHeldFileItCannotRead(t *testing.T) {
	logged := &syncBuffer{}
	old := zlog.Logger
	t.Cleanup(func() { zlog.Logger = old })
	zlog.Logger = zerolog.New(logged)
	f := setup(t)
	path := filepath.Join(f.c.held.dir, heldName(testJob(1, f.clock.now())))
	if err := os.Symlink(path, path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := f.c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	f.c.Wait()
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("the file is gone: %v", err)
	}
	logged.mu.Lock()
	defer logged.mu.Unlock()
	if !strings.Contains(logged.buf.String(), "failed to read the held deliveries") {
		t.Errorf("logged %s", logged.buf.String())
	}
}

// What a start cannot read of its own held folder is read again while it
// runs, with or without other servers.
func TestAHeldFileUnreadAtStartIsSentOnceItCanBeRead(t *testing.T) {
	f := setup(t)
	rcv := newReceiver(t, 200)
	j := f.firstAttempt(t, f.create(t, rcv.URL, "*"))
	path := filepath.Join(f.c.held.dir, heldName(j))
	if err := os.Symlink(path, path); err != nil {
		t.Fatal(err)
	}
	// asleep says a look is over, look lets the next begin.
	asleep, look := make(chan struct{}), make(chan struct{})
	f.c.sleep = func(ctx context.Context, d time.Duration) bool {
		switch d {
		case sweepEvery:
			return sleepCtx(ctx, d)
		case handOverEvery:
			select {
			case asleep <- struct{}{}:
			case <-ctx.Done():
				return false
			}
			select {
			case <-look:
				return true
			case <-ctx.Done():
				return false
			}
		}
		return ctx.Err() == nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := f.c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	<-asleep
	look <- struct{}{}
	<-asleep // still unreadable
	enc, err := j.encode()
	if err != nil {
		t.Fatal(err)
	}
	// Whole at once: a look may be reading.
	whole := filepath.Join(t.TempDir(), "job")
	if err := os.WriteFile(whole, enc, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(whole, path); err != nil {
		t.Fatal(err)
	}
	look <- struct{}{}
	deadline := time.Now().Add(10 * time.Second)
	for f.delivery(t, j.id).Status == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := f.delivery(t, j.id).Status; got != 200 {
		t.Fatalf("delivery = %d", got)
	}
	cancel()
	f.c.Wait()
	if rcv.count() != 1 {
		t.Errorf("sent %d", rcv.count())
	}
}

// A held folder that is a link stays while what it leads to cannot be read.
func TestALinkedHeldFolderThatCannotBeReadStays(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "held")
	if err := os.Symlink(dir, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := takeHeld(newHeld(t.TempDir()), dir); err == nil {
		t.Error("no error")
	}
	if _, err := os.Lstat(dir); err != nil {
		t.Errorf("the link is gone: %v", err)
	}
}

// A load while the server runs leaves alone what is being written. A file
// gone between the listing and the read, done just now, is no error: a link
// to nothing reads that way.
func TestALoadLeavesWhatIsBeingWrittenOrGone(t *testing.T) {
	h := newHeld(t.TempDir())
	h.reserve("2-0-1" + heldSuffix)
	writing := filepath.Join(h.dir, "2-0-1"+heldSuffix+tmpSuffix)
	if err := os.WriteFile(writing, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h.dir, "missing"), filepath.Join(h.dir, "1-0-1"+heldSuffix)); err != nil {
		t.Fatal(err)
	}
	if got, err := h.load(); got != nil || err != nil {
		t.Errorf("loaded %v, %v", got, err)
	}
	if _, err := os.Stat(writing); err != nil {
		t.Errorf("the file being written is gone: %v", err)
	}
}

// A held file that cannot be removed once done is not read and sent again.
func TestAHeldFileThatCannotBeRemovedIsNotReadAgain(t *testing.T) {
	h := newHeld(t.TempDir())
	j := testJob(1, time.Now())
	// A folder with a file in it cannot be removed, by root either.
	if err := os.MkdirAll(filepath.Join(h.dir, heldName(j), "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.reserve(heldName(j))
	h.done(j)
	if h.reserve(heldName(j)) {
		t.Error("forgotten")
	}
}

// A held folder that is a link is taken over, and the link stays.
func TestALinkedHeldFolderStays(t *testing.T) {
	target, dir := t.TempDir(), filepath.Join(t.TempDir(), "held")
	if err := os.Symlink(target, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := newHeld(dir).put(testJob(1, time.Now())); err != nil {
		t.Fatal(err)
	}
	jobs, err := takeHeld(newHeld(t.TempDir()), dir)
	if err != nil || !slices.Equal(ids(jobs), []int64{1}) {
		t.Fatalf("took over %v, %v", ids(jobs), err)
	}
	if _, err := os.Lstat(dir); err != nil {
		t.Errorf("the link is gone: %v", err)
	}
}
