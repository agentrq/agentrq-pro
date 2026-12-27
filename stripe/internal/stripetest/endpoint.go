// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package stripetest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const endpointsPath = "/v1/webhook_endpoints"

// Endpoint is an address that webhooks are sent to, signed with Secret.
type Endpoint struct {
	ID, URL, Secret, Version string
	Events                   []string
	Disabled                 bool
}

// Endpoints are those there are, and AddEndpoint makes one as somebody can in
// Stripe.
func (s *Stripe) Endpoints() []Endpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.endpoints)
}

func (s *Stripe) AddEndpoint(e Endpoint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endpoints = append(s.endpoints, e)
}

func (s *Stripe) listEndpoints() (int, []byte) {
	list := make([]map[string]any, len(s.endpoints))
	for i, e := range s.endpoints {
		list[i] = map[string]any{"object": "webhook_endpoint", "id": e.ID, "url": e.URL}
	}
	body, _ := json.Marshal(map[string]any{"object": "list", "data": list})
	return http.StatusOK, body
}

// endpoint makes one, or changes or deletes the one with id.
func (s *Stripe) endpoint(r *http.Request, id string) (int, []byte) {
	var events []string
	for i := 0; r.Form.Has(fmt.Sprintf("enabled_events[%d]", i)); i++ {
		events = append(events, r.Form.Get(fmt.Sprintf("enabled_events[%d]", i)))
	}
	if id == "" {
		s.endpointsMade++
		e := Endpoint{ID: fmt.Sprintf("we_%d", s.endpointsMade), URL: r.Form.Get("url"), Secret: fmt.Sprintf("whsec_%d", s.endpointsMade), Version: r.Form.Get("api_version"), Events: events}
		s.endpoints = append(s.endpoints, e)
		return http.StatusOK, fmt.Appendf(nil, `{"object":"webhook_endpoint","id":%q,"url":%q,"secret":%q}`, e.ID, e.URL, e.Secret)
	}
	i := slices.IndexFunc(s.endpoints, func(e Endpoint) bool { return e.ID == strings.TrimPrefix(id, "/") })
	if i < 0 {
		return wrong(http.StatusNotFound, "resource_missing")
	}
	if r.Method == http.MethodDelete {
		s.endpoints = slices.Delete(s.endpoints, i, i+1)
	} else {
		s.endpoints[i].Events, s.endpoints[i].Disabled = events, r.Form.Get("disabled") == "true"
	}
	return http.StatusOK, []byte(`{"object":"webhook_endpoint"}`)
}
