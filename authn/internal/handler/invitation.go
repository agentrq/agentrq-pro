// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package handler

import (
	"cmp"
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/mustafaturan/monoflake"

	"github.com/agentrq/agentrq-pro/authn/internal/controller"
	"github.com/agentrq/agentrq-pro/authn/internal/entity"
	"github.com/agentrq/agentrq-pro/authn/internal/mapper"
	"github.com/agentrq/agentrq-pro/authn/internal/view"
)

const (
	// yesCookie carries the token of the invitation a person says yes to
	// through the sign-in they say it by. An address would leave it in logs,
	// and the sign-in's state shows it to the provider.
	yesCookie = "agentrq_invitation_yes"
	// yesSeconds is how long the sign-in may take.
	yesSeconds = 10 * 60
	// maxYes bounds how many cookies of the name are tried: a server on a
	// parent domain may set its own.
	maxYes = 4
)

// tokenOf is the token in the request's body. Only JSON is read: a form on
// another site cannot send that.
func tokenOf(c fiber.Ctx) string {
	var rq view.TokenRequest
	if !strings.HasPrefix(c.Get(fiber.HeaderContentType), fiber.MIMEApplicationJSON) || json.Unmarshal(c.Body(), &rq) != nil {
		return ""
	}
	return rq.Token
}

// readInvitation is the invitation of a link, for whoever has it.
func (h *handler) readInvitation(c fiber.Ctx) error {
	ctx, cancel := h.Request(c)
	defer cancel()
	i, err := h.Invitees.Read(ctx, tokenOf(c))
	if err != nil {
		return failed(c, err, "an invitation could not be read")
	}
	return c.JSON(view.InvitedResponse{Invitation: mapper.InvitedToView(i, false)})
}

// sayYes keeps a person's yes for the sign-in that follows.
func (h *handler) sayYes(c fiber.Ctx) error {
	ctx, cancel := h.Request(c)
	defer cancel()
	token := tokenOf(c)
	if _, err := h.Invitees.Read(ctx, token); err != nil {
		return failed(c, err, "an invitation could not be read")
	}
	h.setYes(c, token, yesSeconds)
	return c.SendStatus(fiber.StatusNoContent)
}

func (h *handler) setYes(c fiber.Ctx, token string, seconds int) {
	c.Cookie(&fiber.Cookie{
		Name: yesCookie, Value: token, MaxAge: seconds, HTTPOnly: true, SameSite: fiber.CookieSameSiteLaxMode,
		// The web app's path begins every address of the server's.
		Path:   h.webApp() + "/api/v1/auth",
		Secure: strings.HasPrefix(h.SignIn.CallbackURL(c, "/"), "https://"),
	})
}

// webApp is the path the web app is at, with no slash at its end.
func (h *handler) webApp() string { return strings.TrimSuffix(h.SignIn.RedirectURL(""), "/") }

func (h *handler) forgetYes(c fiber.Ctx) {
	if len(yesCookies(c)) > 0 {
		h.setYes(c, "", -1)
	}
}

// yesCookies are the values of the request's cookies of a yes.
func yesCookies(c fiber.Ctx) (values []string) {
	for name, value := range c.Request().Header.Cookies() {
		if string(name) == yesCookie && len(value) > 0 && len(values) < maxYes {
			values = append(values, string(value))
		}
	}
	return values
}

// bindYes has the yes count for the sign-in that starts with state alone, if
// it was started by it, and for none if not: another one in this browser may
// end first. A bound yes is the state's hash and the tokens, with dots
// between, which no token has.
//
// A server on a parent domain can set the cookie for a person and send them
// here, so the yes counts only from the server's own page. Browsers say so on
// HTTPS and localhost.
func (h *handler) bindYes(c fiber.Ctx, state string) {
	bound := []string{entity.HashToken(state)}
	for _, value := range yesCookies(c) {
		if !strings.Contains(value, ".") {
			bound = append(bound, value)
		}
	}
	site := c.Get("Sec-Fetch-Site")
	if c.Query("invitation") != "yes" || len(bound) == 1 || site != "" && site != "same-origin" {
		h.forgetYes(c)
		return
	}
	h.setYes(c, strings.Join(bound, "."), yesSeconds)
}

// yesOf are the tokens of the invitation the sign-in with state says yes to.
func yesOf(c fiber.Ctx, state string) []string {
	for _, value := range yesCookies(c) {
		if parts := strings.Split(value, "."); len(parts) > 1 && parts[0] == entity.HashToken(state) {
			return parts[1:]
		}
	}
	return nil
}

// after is where a person who signed in goes: to the invitation's page when
// they said yes to one, or are to be asked, and else where they were going.
func (h *handler) after(c fiber.Ctx, in entity.SignedIn, saidYes bool, to string) string {
	page := h.webApp() + controller.InvitationPage
	path, here := h.pathHere(c, to)
	switch {
	case in.Joined != 0:
		return page + "?joined=" + monoflake.ID(in.Joined).String()
	case in.Waits != "":
		return page + "?wait=" + string(in.Waits)
	case saidYes:
		return page // which says why they did not join
	// One on the way to another host, such as a program that waits for the
	// sign-in, is asked the next time.
	case in.Asks && here:
		return page + "?ask=1&redirect_url=" + url.QueryEscape(path)
	}
	return to
}

// pathHere is the path of to, and whether it is one at the address this
// sign-in is at: the login page gives the whole address of the web app's pages.
func (h *handler) pathHere(c fiber.Ctx, to string) (string, bool) {
	at, err := url.Parse(h.SignIn.CallbackURL(c, "/"))
	u, err2 := url.Parse(to)
	if err != nil || err2 != nil || u.IsAbs() && (u.Scheme != at.Scheme || u.Host != at.Host) {
		return "", false
	}
	u.Scheme, u.Host, u.User = "", "", nil
	u.Path = cmp.Or(u.Path, "/")
	path := u.String()
	return path, strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//")
}

// ownPage lets a request pass that no other site's page sent: a sibling host's
// carries the session's cookie too, and an answer has no body to tell it by.
// The server's own check for its sign-ins is the same. A request with neither
// header, as from a script, is from no site.
func (p OrganizationParams) ownPage(c fiber.Ctx) error {
	site, origin := c.Get("Sec-Fetch-Site"), strings.ToLower(c.Get(fiber.HeaderOrigin))
	switch {
	case site == "same-origin", site == "none", site == "" && origin == "":
		return c.Next()
	// Which CORS lets no other site send: behind a proxy that changes the Host.
	case site == "" && c.Get(fiber.HeaderXRequestedWith) != "":
		return c.Next()
	}
	if _, host, ok := strings.Cut(origin, "://"); ok && (host == strings.ToLower(c.Host()) || slices.Contains(p.Origins, origin)) {
		return c.Next()
	}
	return refused(c, view.Error{Message: "answer the invitation in AgentRQ itself", Code: fiber.StatusForbidden, Reason: "anotherSite"})
}

// person is the signed-in person's id.
func (p OrganizationParams) person(c fiber.Ctx) int64 {
	return monoflake.IDFromBase62(p.PersonID(c)).Int64()
}

func (p OrganizationParams) openInvitation(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	i, theirs, err := p.Members.ReadAs(ctx, p.person(c), tokenOf(c))
	if err != nil {
		return failed(c, err, "an invitation could not be read")
	}
	return c.JSON(view.InvitedResponse{Invitation: mapper.InvitedToView(i, theirs), EmailMatches: &theirs})
}

func (p OrganizationParams) invitedTo(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	open, err := p.Members.InvitedTo(ctx, p.person(c))
	if err != nil {
		return failed(c, err, "a person's invitations could not be read")
	}
	return c.JSON(mapper.InvitedListToView(open))
}

func (p OrganizationParams) accept(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	account, err := p.Members.Accept(ctx, p.person(c), monoflake.IDFromBase62(c.Params("id")).Int64())
	if err != nil {
		return failed(c, err, "an invitation could not be accepted")
	}
	return c.JSON(view.AcceptedResponse{AccountID: monoflake.ID(account).String()})
}

func (p OrganizationParams) decline(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Members.Decline(ctx, p.person(c), monoflake.IDFromBase62(c.Params("id")).Int64()); err != nil {
		return failed(c, err, "an invitation could not be declined")
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (p OrganizationParams) later(c fiber.Ctx) error {
	ctx, cancel := p.Request(c)
	defer cancel()
	if err := p.Members.Later(ctx, p.person(c)); err != nil {
		return failed(c, err, "a person's invitations could not be put off")
	}
	return c.SendStatus(fiber.StatusNoContent)
}
