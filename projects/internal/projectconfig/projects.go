// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package projectconfig

import (
	"fmt"

	"github.com/agentrq/agentrq/backend/addon"
)

// ProjectsConfig is the projects block: teams' projects and issues, and the
// commercial license's key. Every cap's 0 is no cap.
type ProjectsConfig struct {
	MaxPerTeam              int `yaml:"maxPerTeam"`
	MaxActivePerTeam        int `yaml:"maxActivePerTeam"`
	MaxIssuesPerProject     int `yaml:"maxIssuesPerProject"`
	MaxMilestonesPerProject int `yaml:"maxMilestonesPerProject"`
	MaxLinksPerProject      int `yaml:"maxLinksPerProject"`
	MaxWorkspacesPerProject int `yaml:"maxWorkspacesPerProject"`
	MaxLinksPerIssue        int `yaml:"maxLinksPerIssue"`
	MaxBlockersPerIssue     int `yaml:"maxBlockersPerIssue"`
	// How many projects, and apart from them issues, one account may create
	// in a minute, at most one a second; 0 is no limit. Issues an event
	// creates are not counted.
	MaxCreatesPerMinute int `yaml:"maxCreatesPerMinute"`
	// LicenseKey is the commercial license's key; without one, the add-on
	// runs for noncommercial use.
	LicenseKey string `yaml:"licenseKey"`
}

// Block is the config block the projects are read from.
const Block = "projects"

// Defaults seed the block. Each cap's 0 is no cap; licenseKey is the
// commercial license's key, which an admin may also paste on the config
// page: without one, the add-on runs for noncommercial use.
const Defaults = `enabled: ${AGENTRQ_PROJECTS_ENABLED:false}
maxPerTeam: ${AGENTRQ_PROJECTS_MAX_PER_TEAM:100}
maxActivePerTeam: ${AGENTRQ_PROJECTS_MAX_ACTIVE_PER_TEAM:20}
maxIssuesPerProject: ${AGENTRQ_PROJECTS_MAX_ISSUES_PER_PROJECT:2000}
maxMilestonesPerProject: ${AGENTRQ_PROJECTS_MAX_MILESTONES_PER_PROJECT:50}
maxLinksPerProject: ${AGENTRQ_PROJECTS_MAX_LINKS_PER_PROJECT:100}
maxWorkspacesPerProject: ${AGENTRQ_PROJECTS_MAX_WORKSPACES_PER_PROJECT:50}
maxLinksPerIssue: ${AGENTRQ_PROJECTS_MAX_LINKS_PER_ISSUE:500}
maxBlockersPerIssue: ${AGENTRQ_PROJECTS_MAX_BLOCKERS_PER_ISSUE:50}
maxCreatesPerMinute: ${AGENTRQ_PROJECTS_MAX_CREATES_PER_MINUTE:10}
licenseKey: ${AGENTRQ_ADDONS_PROJECTS_LICENSE_KEY:}
`

// Load reads the projects block, refusing a negative cap.
func Load(c addon.Config) (ProjectsConfig, error) {
	var cfg ProjectsConfig
	if err := c.Populate(Block, &cfg); err != nil {
		return ProjectsConfig{}, fmt.Errorf("%s: %w", Block, err)
	}
	if err := checkProjects(cfg); err != nil {
		return ProjectsConfig{}, err
	}
	return cfg, nil
}

// checkProjects refuses a negative cap, naming its key.
func checkProjects(c ProjectsConfig) error {
	for _, n := range []struct {
		key string
		v   int
	}{
		{"projects.maxPerTeam", c.MaxPerTeam},
		{"projects.maxActivePerTeam", c.MaxActivePerTeam},
		{"projects.maxIssuesPerProject", c.MaxIssuesPerProject},
		{"projects.maxMilestonesPerProject", c.MaxMilestonesPerProject},
		{"projects.maxLinksPerProject", c.MaxLinksPerProject},
		{"projects.maxWorkspacesPerProject", c.MaxWorkspacesPerProject},
		{"projects.maxLinksPerIssue", c.MaxLinksPerIssue},
		{"projects.maxBlockersPerIssue", c.MaxBlockersPerIssue},
		{"projects.maxCreatesPerMinute", c.MaxCreatesPerMinute},
	} {
		if n.v < 0 {
			return fmt.Errorf("%s: %d is negative", n.key, n.v)
		}
	}
	return nil
}

// ProjectCapSettings are the admin's projects settings the projects
// controller meets: each cap's 0 is no cap. MaxIssuesPerProject,
// MaxLinksPerIssue and MaxBlockersPerIssue are enforced by issues, and shown
// by projects.
type ProjectCapSettings struct {
	MaxProjectsPerTeam       int
	MaxActiveProjectsPerTeam int
	MaxIssuesPerProject      int
	MaxMilestonesPerProject  int
	MaxLinksPerProject       int
	MaxWorkspacesPerProject  int
	MaxLinksPerIssue         int
	MaxBlockersPerIssue      int
}

// IssueCapSettings are those the issues controller meets.
type IssueCapSettings struct {
	MaxIssuesPerProject     int
	MaxWorkspacesPerProject int
	MaxLinksPerIssue        int
	MaxBlockersPerIssue     int
}

// ProjectCaps are the caps the projects controller meets.
func ProjectCaps(c ProjectsConfig) ProjectCapSettings {
	return ProjectCapSettings{
		MaxProjectsPerTeam:       c.MaxPerTeam,
		MaxActiveProjectsPerTeam: c.MaxActivePerTeam,
		MaxIssuesPerProject:      c.MaxIssuesPerProject,
		MaxMilestonesPerProject:  c.MaxMilestonesPerProject,
		MaxLinksPerProject:       c.MaxLinksPerProject,
		MaxWorkspacesPerProject:  c.MaxWorkspacesPerProject,
		MaxLinksPerIssue:         c.MaxLinksPerIssue,
		MaxBlockersPerIssue:      c.MaxBlockersPerIssue,
	}
}

// IssueCaps are the caps the issues controller meets.
func IssueCaps(c ProjectsConfig) IssueCapSettings {
	return IssueCapSettings{
		MaxIssuesPerProject:     c.MaxIssuesPerProject,
		MaxWorkspacesPerProject: c.MaxWorkspacesPerProject,
		MaxLinksPerIssue:        c.MaxLinksPerIssue,
		MaxBlockersPerIssue:     c.MaxBlockersPerIssue,
	}
}
