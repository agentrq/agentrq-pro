// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package license

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

// A key that is valid today goes before one that has ended, and of two that
// have ended the last to end is named. Each key is tried once, blanks not.
func TestChoose(t *testing.T) {
	day := 24 * time.Hour
	good := map[string]License{
		"good": {ServerName: "good", Type: NonCommercial}, "until": {ServerName: "until", ExpiresAt: now.Add(day)},
		"old": {ServerName: "old", ExpiresAt: now.Add(-day)}, "older": {ServerName: "older", ExpiresAt: now.Add(-2 * day)},
	}
	for name, c := range map[string]struct {
		keys, tried []string
		ended       bool
		err         error
		log         string
	}{
		"valid":         {[]string{" good ", "until"}, []string{"good"}, false, nil, `"server":"good"`},
		"valid until":   {[]string{"until"}, []string{"until"}, false, nil, `"until":`},
		"ended, valid":  {[]string{"old", "good"}, []string{"old", "good"}, false, nil, `"server":"good"`},
		"both ended":    {[]string{"old", "older"}, []string{"old", "older"}, true, nil, `"server":"old"`},
		"another's":     {[]string{"other", "", "other"}, []string{"other"}, false, ErrNotThisServer, `"accepted":["agentrq.example"]`},
		"there is none": {[]string{" "}, nil, false, ErrNoKey, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			real := zlog.Logger
			zlog.Logger = zerolog.New(&log)
			defer func() { zlog.Logger = real }()
			var tried []string
			l, ended, err := Choose(Choice{Edition: Commercial, Keys: c.keys, Names: []string{"agentrq.example"}, Now: now, Cover: func(edition, key string, names []string, at time.Time) (License, error) {
				if edition != Commercial || !slices.Equal(names, []string{"agentrq.example"}) || at != now {
					t.Errorf("asked for %s, %q at %s", edition, names, at)
				}
				tried = append(tried, key)
				l, ok := good[key]
				if !ok {
					return License{}, ErrNotThisServer
				}
				return l, nil
			}})
			if ended != c.ended || !errors.Is(err, c.err) || !slices.Equal(tried, c.tried) {
				t.Errorf("ended %v, %v, having tried %q", ended, err, tried)
			}
			if of := good[strings.TrimSpace(append(c.tried, "")[max(len(c.tried)-1, 0)])]; !c.ended && !reflect.DeepEqual(l, of) || c.ended && l.ServerName != "old" {
				t.Errorf("licensed by %+v, want %+v", l, of)
			}
			if got := log.String(); !strings.Contains(got, c.log) || strings.Count(got, "\n") != min(len(c.log), 1) {
				t.Errorf("logged %s", got)
			}
		})
	}
}
