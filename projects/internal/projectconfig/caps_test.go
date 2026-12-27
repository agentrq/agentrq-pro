// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Outside the package: the controllers take their caps' types from it.
package projectconfig_test

import (
	"testing"

	"github.com/agentrq/agentrq-pro/projects/internal/issue"
	"github.com/agentrq/agentrq-pro/projects/internal/project"
	"github.com/agentrq/agentrq-pro/projects/internal/projectconfig"
)

// Every setting reaches the controller that meets it, under its own name.
func TestProjectsCapsReachTheControllers(t *testing.T) {
	c := projectconfig.ProjectsConfig{MaxPerTeam: 1, MaxActivePerTeam: 2, MaxIssuesPerProject: 3, MaxMilestonesPerProject: 4,
		MaxLinksPerProject: 5, MaxWorkspacesPerProject: 6, MaxLinksPerIssue: 7, MaxBlockersPerIssue: 9, MaxCreatesPerMinute: 8}
	if got, want := projectconfig.ProjectCaps(c), (project.Caps{MaxProjectsPerTeam: 1, MaxActiveProjectsPerTeam: 2,
		MaxIssuesPerProject: 3, MaxMilestonesPerProject: 4, MaxLinksPerProject: 5, MaxWorkspacesPerProject: 6, MaxLinksPerIssue: 7, MaxBlockersPerIssue: 9}); got != want {
		t.Errorf("ProjectCaps = %+v, want %+v", got, want)
	}
	if got, want := projectconfig.IssueCaps(c), (issue.Caps{MaxIssuesPerProject: 3, MaxWorkspacesPerProject: 6, MaxLinksPerIssue: 7, MaxBlockersPerIssue: 9}); got != want {
		t.Errorf("IssueCaps = %+v, want %+v", got, want)
	}
}
