//go:build agentrq_qa

// SPDX-License-Identifier: LicenseRef-PolyForm-Noncommercial-1.0.0

package peopleproof

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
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
