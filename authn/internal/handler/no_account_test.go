package handler

import (
	"context"
	"slices"
	"testing"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
)

type hasNone struct{ controller.Organizations }

func (hasNone) HasNone(_ context.Context, personID int64) (bool, error) { return personID == 9, nil }

func TestNoAccount(t *testing.T) {
	n := NoAccount(hasNone{})
	if want := []string{"/no-organization", "/organization-invitation"}; !slices.Equal(n.Pages, want) {
		t.Errorf("pages %q", n.Pages)
	}
	if want := append(AnswerRoutes(), "organization:create", "organization:list"); !slices.Equal(n.Open, want) {
		t.Errorf("open %q", n.Open)
	}
	for id, want := range map[int64]bool{9: true, 7: false} {
		if is, err := n.Is(t.Context(), id); is != want || err != nil {
			t.Errorf("%d: %v, %v", id, is, err)
		}
	}
}
