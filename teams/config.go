// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teams

import (
	"cmp"
	"fmt"

	"github.com/agentrq/agentrq-pro/teams/teamskill"
	"github.com/agentrq/agentrq/backend/addon"
)

// Block is the config block Teams reads.
const Block = "teams"

// Defaults seed the teams block. Teams is off until an admin turns it on. A
// team may create at most maxInvitesPerDay invitations in any 24 hours,
// revoked ones included; 0 turns invitations off. One account may create at
// most maxInvitesPerUserPerDay across all its teams in the same window; 0 is
// no per-account cap. One account may be in at most maxTeamsPerUser teams;
// past it, creating or joining a team is refused, and an account already past
// it keeps its teams; 0 is no cap. emailInvites emails each invitation when
// the server sends email; off, the inviter shares the link by hand. A team
// workspace holds at most maxSkillsPerWorkspace skills; 0 is the default,
// 100. licenseKey is the add-on's license key: without one, it runs on the
// server's, or on Projects' own (licensed).
const Defaults = `enabled: ${AGENTRQ_TEAMS_ENABLED:false}
maxInvitesPerDay: ${AGENTRQ_TEAMS_MAX_INVITES_PER_DAY:10}
maxInvitesPerUserPerDay: ${AGENTRQ_TEAMS_MAX_INVITES_PER_USER_PER_DAY:20}
maxTeamsPerUser: ${AGENTRQ_TEAMS_MAX_TEAMS_PER_USER:0}
emailInvites: ${AGENTRQ_TEAMS_EMAIL_INVITES:true}
maxSkillsPerWorkspace: ${AGENTRQ_TEAMS_MAX_SKILLS_PER_WORKSPACE:100}
licenseKey: ${AGENTRQ_ADDONS_TEAMS_LICENSE_KEY:}
`

// Config is the teams block.
type Config struct {
	// MaxInvitesPerDay is how many invitations one team may create in any 24
	// hours; 0 turns invitations off.
	MaxInvitesPerDay int `yaml:"maxInvitesPerDay"`
	// MaxInvitesPerUserPerDay is how many invitations one account may create
	// in any 24 hours, across all its teams; 0 is no such cap.
	MaxInvitesPerUserPerDay int `yaml:"maxInvitesPerUserPerDay"`
	// MaxTeamsPerUser is how many teams one account may be in; 0 is no cap.
	// Accounts already past it keep their teams.
	MaxTeamsPerUser int `yaml:"maxTeamsPerUser"`
	// MaxSkillsPerWorkspace is the most skills one team workspace may hold;
	// 0 is teamskill.DefaultSkillsPerWorkspace.
	MaxSkillsPerWorkspace int `yaml:"maxSkillsPerWorkspace"`
	// EmailInvites is whether invitations are emailed when the server sends
	// email; off, the inviter shares the link by hand.
	EmailInvites bool `yaml:"emailInvites"`
	// LicenseKey is the add-on's own license key, tried before the server's.
	LicenseKey string `yaml:"licenseKey"`
}

// load reads the teams block, refusing a negative limit.
func load(c addon.Config) (Config, error) {
	var cfg Config
	if err := c.Populate(Block, &cfg); err != nil {
		return Config{}, fmt.Errorf("%s: %w", Block, err)
	}
	if err := checkLimits(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// check refuses a teams block an admin may not save: a negative limit, or a
// license key that is set and is not genuine, or does not cover Teams. The
// server runs it on every save and at every start, on or off, so a key that
// has merely ended passes: it must not stop the server, and the start logs it.
func check(c addon.Config) error {
	cfg, err := load(c)
	if err != nil {
		return err
	}
	return checkOwnKey(cfg.LicenseKey)
}

// checkLimits refuses a negative limit, naming its key.
func checkLimits(c Config) error {
	for _, n := range []struct {
		key string
		v   int
	}{
		{"teams.maxInvitesPerDay", c.MaxInvitesPerDay},
		{"teams.maxInvitesPerUserPerDay", c.MaxInvitesPerUserPerDay},
		{"teams.maxTeamsPerUser", c.MaxTeamsPerUser},
		{"teams.maxSkillsPerWorkspace", c.MaxSkillsPerWorkspace},
	} {
		if n.v < 0 {
			return fmt.Errorf("%s: %d is negative", n.key, n.v)
		}
	}
	return nil
}

// maxSkills is the most skills one team workspace may hold: 0 is the
// default.
func (c Config) maxSkills() int {
	return cmp.Or(c.MaxSkillsPerWorkspace, teamskill.DefaultSkillsPerWorkspace)
}
