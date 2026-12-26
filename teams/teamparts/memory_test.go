// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamparts

import (
	"context"
	"errors"
	"testing"

	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/internal/people/peopletest"
	"github.com/agentrq/agentrq-pro/teams/teamrepo"
	"github.com/agentrq/agentrq/backend/addon"
)

// failingPeers is repo with workspace 200's two peers, whose memory
// exclusions or read check fail as asked.
type failingPeers struct {
	repo
	exclusions, check error
}

func (f failingPeers) ListTeamPeerWorkspaces(context.Context, int64) ([]teamrepo.TeamWorkspacePeer, error) {
	return []teamrepo.TeamWorkspacePeer{
		{TeamID: 7, TeamWorkspaceID: 8, WorkspaceID: 200, UserID: 2, OwnerName: "bob"},
		{TeamID: 7, TeamWorkspaceID: 8, WorkspaceID: 31, UserID: 1, OwnerName: "Alice"},
	}, nil
}

func (f failingPeers) ListMemoryExclusions(context.Context, int64, int64) ([]int64, error) {
	return nil, f.exclusions
}

func (f failingPeers) CanReadWorkspaceInTeam(context.Context, int64, int64, int64) (bool, error) {
	return false, f.check
}

// A team memory's failed exclusions read fails the index and a teammate's
// read; a failed read check fails the teammate's read.
func TestATeamMemoryReportsItsFailures(t *testing.T) {
	ctx := context.Background()
	boom := errors.New("boom")
	mem := Parts(failingPeers{exclusions: boom}, nil).WorkspaceMemory
	if _, err := mem.Peers(ctx, 2, 200); !errors.Is(err, boom) {
		t.Errorf("the index, the exclusions: %v", err)
	}
	if _, err := mem.Readable(ctx, 2, 200, 31); !errors.Is(err, boom) {
		t.Errorf("a teammate's, the exclusions: %v", err)
	}
	mem = Parts(failingPeers{check: boom}, nil).WorkspaceMemory
	if _, err := mem.Readable(ctx, 2, 200, 31); !errors.Is(err, boom) {
		t.Errorf("a teammate's, the check: %v", err)
	}
}

// One owner with two shared workspaces of the name is two lines, by
// workspace.
func TestATeamMemoryIndexOrdersOneOwnersWorkspaces(t *testing.T) {
	index := Parts(repo{}, nil).WorkspaceMemory.Index
	got := index([]addon.MemoryPeer{{WorkspaceID: 41, OwnerName: "Ann"}, {WorkspaceID: 40, OwnerName: "ann"}}, 10)
	want := IndexHeader + "\nann: " + monoflake.ID(40).String() + "/memory.md\nAnn: " + monoflake.ID(41).String() + "/memory.md\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A member whose account has no name is listed as a member, and the
// agent's own is still marked.
func TestATeamMemoryIndexNamesAnUnnamedMember(t *testing.T) {
	index := Parts(repo{}, nil).WorkspaceMemory.Index
	got := index([]addon.MemoryPeer{{WorkspaceID: 41, OwnerName: "Bob"}, {WorkspaceID: 40}}, 40)
	want := IndexHeader + "\nA member: " + monoflake.ID(40).String() + "/memory.md (your actual memory that you can update)\nBob: " + monoflake.ID(41).String() + "/memory.md\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A team memory names each workspace's owner as the server's accounts do,
// all of the index's in one read, and fails when they cannot be read.
func TestATeamMemorysOwnersAreTheServersAccounts(t *testing.T) {
	ctx := context.Background()
	asked := 0
	users := func(ctx context.Context, ids []int64) (map[int64]addon.User, error) {
		asked++
		return peopletest.Users(addon.User{ID: 1, Name: "Ann"}, addon.User{ID: 2, Name: "Ben"})(ctx, ids)
	}
	mem := Parts(readablePeers{}, users).WorkspaceMemory
	peers, err := mem.Peers(ctx, 2, 200)
	if err != nil || len(peers) != 2 || peers[0].OwnerName != "Ben" || peers[1].OwnerName != "Ann" || asked != 1 {
		t.Errorf("the index: %+v, %v after %d reads", peers, err, asked)
	}
	if p, err := mem.Readable(ctx, 2, 200, 31); err != nil || p.OwnerName != "Ann" {
		t.Errorf("a teammate's: %+v, %v", p, err)
	}
	boom := errors.New("boom")
	mem = Parts(readablePeers{}, func(context.Context, []int64) (map[int64]addon.User, error) { return nil, boom }).WorkspaceMemory
	if _, err := mem.Peers(ctx, 2, 200); !errors.Is(err, boom) {
		t.Errorf("the index without the accounts: %v", err)
	}
	if _, err := mem.Readable(ctx, 2, 200, 31); !errors.Is(err, boom) {
		t.Errorf("a teammate's without the accounts: %v", err)
	}
}

// readablePeers is failingPeers whose reads are all allowed.
type readablePeers struct{ failingPeers }

func (readablePeers) CanReadWorkspaceInTeam(context.Context, int64, int64, int64) (bool, error) {
	return true, nil
}
