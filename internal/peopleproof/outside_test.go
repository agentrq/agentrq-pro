//go:build agentrq_qa

// SPDX-License-Identifier: LicenseRef-PolyForm-Noncommercial-1.0.0

package peopleproof

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The server registers some addresses beside its REST router, on the mux that
// serves it, which cannot say what is on it. So they are read from the source
// of the server and of the add-ons: the pattern of every registration, and
// the keys of a table of handlers registered in a loop.
func registered(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..")
	var out []string
	seen := token.NewFileSet()
	must(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case "node_modules", ".git", "servertest":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(seen, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(filepath.ToSlash(path), "../../")
		text := func(e ast.Expr) string {
			var b strings.Builder
			must(t, printer.Fprint(&b, seen, e))
			return b.String()
		}
		for _, decl := range file.Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			var patterns, table []string
			ast.Inspect(function, func(node ast.Node) bool {
				switch n := node.(type) {
				case *ast.CallExpr:
					called, ok := n.Fun.(*ast.SelectorExpr)
					if ok && (called.Sel.Name == "Handle" || called.Sel.Name == "HandleFunc") && len(n.Args) == 2 &&
						strings.Contains(strings.ToLower(text(called.X)), "mux") {
						patterns = append(patterns, text(n.Args[0]))
					}
				case *ast.CompositeLit:
					if kind, ok := n.Type.(*ast.MapType); ok && text(kind.Value) == "http.Handler" {
						for _, element := range n.Elts {
							if pair, ok := element.(*ast.KeyValueExpr); ok {
								table = append(table, text(pair.Key))
							}
						}
					}
				}
				return true
			})
			if len(patterns) == 0 {
				continue
			}
			for _, p := range append(patterns, table...) {
				out = append(out, name+": "+p)
			}
		}
		return nil
	}))
	slices.Sort(out)
	return slices.Compact(out)
}

// What asks each of them who may use it.
const (
	// open is told to anybody, and says nothing of anybody.
	open = "TestWhatIsToldToAnybody"
	// signed is refused without a credential of its own.
	signed = "TestNothingIsOpenedWithoutACredential"
)

const (
	coremcp = "agentrq/backend/internal/handler/coremcp/coremcp.go: "
	static  = "agentrq/backend/internal/handler/mcp/static.go: "
	oauth   = "agentrq/backend/internal/handler/mcp/static_oauth.go: "
	app     = "agentrq/backend/internal/app/app.go: "
	slack   = "agentrq/backend/internal/handler/slack/slack.go: "
)

// outside is every registration beside the REST router, and the test that
// asks about it. A new one fails until it is named here.
var outside = map[string]string{
	app + `health.LivePath`:                                                       open,
	app + `health.ReadyPath`:                                                      open,
	coremcp + `"/.well-known/oauth-authorization-server"`:                         open,
	coremcp + `"/.well-known/oauth-protected-resource"`:                           open,
	coremcp + `"/.well-known/oauth-protected-resource/mcp"`:                       open,
	coremcp + `"/auth.md"`:                                                        open,
	coremcp + `"/mcp"`:                                                            signed,
	coremcp + `"/mcp/.well-known/oauth-authorization-server"`:                     open,
	coremcp + `"/mcp/oauth2/authorize"`:                                           signed,
	coremcp + `"/mcp/oauth2/register"`:                                            open,
	coremcp + `"/mcp/oauth2/token"`:                                               signed,
	coremcp + `manifestPath`:                                                      open,
	coremcp + `openAIChallengePath`:                                               open,
	coremcp + `hostPattern + "/"`:                                                 signed,
	coremcp + `hostPattern + "/.well-known/oauth-authorization-server"`:           open,
	coremcp + `hostPattern + "/.well-known/oauth-protected-resource"`:             open,
	coremcp + `hostPattern + "/.well-known/oauth-protected-resource/mcp"`:         open,
	coremcp + `hostPattern + "/auth.md"`:                                          open,
	coremcp + `hostPattern + "/oauth2/authorize"`:                                 signed,
	coremcp + `hostPattern + "/oauth2/register"`:                                  open,
	coremcp + `hostPattern + "/oauth2/token"`:                                     signed,
	coremcp + `hostPattern + "/robots.txt"`:                                       open,
	coremcp + `hostPattern + manifestPath`:                                        open,
	coremcp + `hostPattern + openAIChallengePath`:                                 open,
	static + `host + staticPath`:                                                  "TestARemovedMembersTokenIsRefused",
	static + `host + staticPath + "/{$}"`:                                         "TestARemovedMembersTokenIsRefused",
	static + `host + "/mcp/{workspaceID}"`:                                        open,
	static + `host + "/mcp/{workspaceID}/{rest...}"`:                              open,
	static + `host + "/.well-known/oauth-protected-resource/mcp/{workspaceID}"`:   open,
	static + `host + "/.well-known/oauth-authorization-server/mcp/{workspaceID}"`: open,
	oauth + `host + path`:                                                         open,
	oauth + `"/.well-known/oauth-protected-resource" + staticPath`:                open,
	oauth + `staticPath + "/.well-known/oauth-protected-resource"`:                open,
	oauth + `"/.well-known/oauth-authorization-server" + staticPath`:              open,
	oauth + `staticPath + "/.well-known/oauth-authorization-server"`:              open,
	oauth + `staticPath + "/oauth2/authorize"`:                                    signed,
	oauth + `staticPath + "/oauth2/token"`:                                        signed,
	oauth + `staticPath + "/oauth2/register"`:                                     open,
	app + `"/"`:                                             "the REST router: TestEveryRouteHasACase",
	app + `"/api/v1/browser/connect"`:                       signed,
	app + `"/api/v1/daemon/connect"`:                        signed,
	app + `"/api/v1/events/stream"`:                         "TestARemovedMemberIsRefused",
	app + `"/api/v1/sessions/{id}/terminal"`:                "TestARemovedMembersSocketsAreEnded",
	app + `"/api/v1/workspaces/{id}/events"`:                "TestARemovedMemberIsRefused",
	"agentrq/backend/internal/app/acp.go: host + acpV1Path": "TestARemovedMembersSocketsAreEnded",
	slack + `"/slack/oauth/callback"`:                       signed,
	slack + `PathCommands`:                                  signed,
	slack + `PathEvents`:                                    signed,
	slack + `PathInteractions`:                              signed,
}

// A new registration beside the REST router without a case fails.
func TestEveryRegistrationBesideTheRouterHasACase(t *testing.T) {
	found := registered(t)
	for _, key := range found {
		if _, ok := outside[key]; !ok {
			t.Errorf("%s has no case: say in outside_test.go what asks about it", key)
		}
	}
	for key := range outside {
		if !slices.Contains(found, key) {
			t.Errorf("%s is not registered any more", key)
		}
	}
}

// Each test the table above names is one there is.
func TestEveryNamedTestIsThere(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	must(t, err)
	var there []string
	for _, path := range files {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		must(t, err)
		for _, decl := range file.Decls {
			if function, ok := decl.(*ast.FuncDecl); ok {
				there = append(there, function.Name.Name)
			}
		}
	}
	for key, by := range outside {
		if name := by[strings.LastIndex(by, " ")+1:]; !slices.Contains(there, name) {
			t.Errorf("%s: there is no test %s", key, name)
		}
	}
}

// What anybody is told is the same for the founder, for somebody of another
// organization and for nobody, and holds nothing of the founder's.
func TestWhatIsToldToAnybody(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	outsider := s.signIn(outsiderTag + "@example.org")
	theirs := s.make(founder, founderTag)
	hidden := secrets(theirs, founderTag)
	workspace, none := theirs["workspace"], missing(theirs)["workspace"]
	paths := []string{
		"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp",
		"/mcp/.well-known/oauth-authorization-server", "/auth.md", "/.well-known/mcp.json", "/.well-known/openai-apps-challenge",
		"/.well-known/oauth-protected-resource/mcp/workspace", "/mcp/workspace/.well-known/oauth-protected-resource",
		"/.well-known/oauth-authorization-server/mcp/workspace", "/mcp/workspace/.well-known/oauth-authorization-server",
		"/mcp/{}", "/mcp/{}/more", "/.well-known/oauth-protected-resource/mcp/{}", "/.well-known/oauth-authorization-server/mcp/{}",
		"/healthz", "/readyz",
	}
	for _, path := range paths {
		at := strings.ReplaceAll(path, "{}", workspace)
		want := s.send(nil, request{method: "GET", path: strings.ReplaceAll(path, "{}", none)})
		for _, p := range []*person{nil, founder, outsider} {
			got := s.send(p, request{method: "GET", path: at})
			if a, b := timeless(shape(got, []string{workspace})), timeless(shape(want, []string{none})); a != b {
				t.Errorf("GET %s:\n  one:   %s\n  other: %s", path, clip(a), clip(b))
			}
			if h := held(whole(got), []string{workspace}, hidden); h != nil {
				t.Errorf("GET %s: the answer holds %v", path, h)
			}
		}
	}
}

// What takes a credential of its own, a session not being one, is refused
// without it.
func TestNothingIsOpenedWithoutACredential(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	for _, c := range []struct {
		method, path string
		status       int
	}{
		{"POST", "/mcp", 401},
		{"GET", "/mcp/oauth2/authorize", 400},
		{"POST", "/mcp/oauth2/token", 400},
		{"POST", "/mcp/workspace", 401},
		{"GET", "/mcp/workspace/oauth2/authorize", 400},
		{"POST", "/mcp/workspace/oauth2/token", 400},
		{"GET", "/api/v1/browser/connect", 401},
		{"GET", "/api/v1/daemon/connect", 401},
		{"GET", "/api/v1/sessions/abc/terminal", 404},
		{"GET", "/api/acp/v1", 401},
		{"GET", "/slack/oauth/callback", 307},
		{"POST", "/slack/commands", 401},
		{"POST", "/slack/events", 401},
		{"POST", "/slack/interactions", 401},
	} {
		body := ""
		if c.method == "POST" {
			body = "{}"
		}
		// A session is no credential for these.
		for _, p := range []*person{nil, founder} {
			if got := s.send(p, request{method: c.method, path: c.path, body: body}); got.status != c.status {
				t.Errorf("%s %s: %d expected, answered %d %s", c.method, c.path, c.status, got.status, clip(got.body))
			}
		}
	}
}

// Every route that is about a person or an account is refused without a
// session.
func TestNobodySignedInIsAnsweredNothing(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	theirs := s.make(founder, founderTag)
	s.settled(theirs, founderTag)
	before := s.lasting(theirs)
	for _, key := range inOrder(s.listed()) {
		r, ok := routes[key]
		// Logging out without a session is nothing to refuse.
		if !ok || r.of != ofAccount && r.of != ofPerson || key == "POST /api/v1/auth/logout" {
			continue
		}
		for _, r := range r.variants() {
			all := make([]things, len(r.kinds()))
			for i := range all {
				all[i] = theirs
			}
			rq, err := r.request(key, drawn(r.kinds(), all), theirs)
			must(t, err)
			if got := s.send(nil, rq); got.status != http.StatusUnauthorized {
				t.Errorf("%s: 401 expected, answered %d %s", key, got.status, clip(got.body))
			}
		}
	}
	s.unchanged("with no session", before, theirs)
}
