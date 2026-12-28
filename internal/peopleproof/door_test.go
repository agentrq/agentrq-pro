//go:build agentrq_qa

// SPDX-License-Identifier: LicenseRef-PolyForm-Noncommercial-1.0.0

package peopleproof

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// connected is an application somebody has let in to the account their browser is
// turned to, through the sign-in and consent steps.
type connected struct{ access, refresh, client, session string }

var consentField = regexp.MustCompile(`name="consent" value="([^"]+)"`)

const (
	backTo   = "http://localhost:7777/callback"
	verifier = "walk-verifier-walk-verifier-walk-verifier-0123456789"
)

func (s *site) connect(p *person) *connected {
	t := s.t
	t.Helper()
	registered := s.send(nil, request{method: http.MethodPost, path: "/mcp/oauth2/register", body: `{"client_name":"walk","redirect_uris":["` + backTo + `"]}`})
	var client struct {
		ID string `json:"client_id"`
	}
	require.NoError(t, json.Unmarshal([]byte(registered.body), &client), registered.body)
	challenge := sha256.Sum256([]byte(verifier))
	ask := "/mcp/oauth2/authorize?" + url.Values{"response_type": {"code"}, "client_id": {client.ID}, "redirect_uri": {backTo}, "state": {"s"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}.Encode()
	page := s.send(p, request{method: http.MethodGet, path: ask})
	shown := consentField.FindStringSubmatch(page.body)
	require.NotNil(t, shown, "%s is shown no consent page: %d %s", p.email, page.status, clip(page.body))
	allowed := s.send(p, request{method: http.MethodPost, path: ask, contentType: "application/x-www-form-urlencoded",
		body: url.Values{"consent": {shown[1]}, "decision": {"allow"}, "access": {"rw"}}.Encode()})
	require.Equal(t, http.StatusFound, allowed.status, allowed.body)
	to, err := url.Parse(allowed.header.Get("Location"))
	require.NoError(t, err)
	got := s.token(url.Values{"grant_type": {"authorization_code"}, "code": {to.Query().Get("code")}, "client_id": {client.ID},
		"redirect_uri": {backTo}, "code_verifier": {verifier}})
	var tokens struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	require.NoError(t, json.Unmarshal([]byte(got.body), &tokens), got.body)
	require.NotEmpty(t, tokens.Access, got.body)
	a := &connected{access: tokens.Access, refresh: tokens.Refresh, client: client.ID}
	opened := s.say(a, `"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"walk","version":"1"}}`)
	require.Equal(t, http.StatusOK, opened.status, opened.body)
	a.session = opened.header.Get("Mcp-Session-Id")
	return a
}

func (s *site) token(form url.Values) answer {
	s.t.Helper()
	return s.send(nil, request{method: http.MethodPost, path: "/mcp/oauth2/token", contentType: "application/x-www-form-urlencoded", body: form.Encode()})
}

// say sends the app one message at the agent door.
func (s *site) say(a *connected, message string) answer {
	s.t.Helper()
	header := map[string]string{"Authorization": "Bearer " + a.access, "Accept": "application/json, text/event-stream"}
	if a.session != "" {
		header["Mcp-Session-Id"] = a.session
	}
	return s.send(nil, request{method: http.MethodPost, path: "/mcp", body: `{"jsonrpc":"2.0","id":1,` + message + `}`, header: header})
}

// doorCase is one action of one tool: its payload, where {kind} is a thing's
// id or name and {new} a name nothing has yet; fails is what the founder is
// told when they do not succeed. A member is told what the founder is.
type doorCase struct{ payload, fails string }

// several is what anybody's app is told of what only the account's own person
// does, once others work in the account.
const several = "several people work in this account"

const inWorkspace, onTask = `"workspaceId":"{workspace}"`, `"workspaceId":"{workspace}","taskId":"{task}"`

// ask is a case with these fields.
func ask(fields ...string) doorCase {
	return doorCase{payload: "{" + strings.Join(fields, ",") + "}"}
}

func (c doorCase) failing(why string) doorCase { c.fails = why; return c }

const team, issue = `"teamId":"{team}"`, `"teamId":"{team}","issueId":"{issue}"`

var door = map[string]doorCase{
	"events list":          ask(),
	"events create":        ask(`"name":"ev_{new}"`),
	"events get":           ask(`"eventId":"{event}"`),
	"events update":        ask(`"eventId":"{event}","payloadGuidelines":"g"`),
	"events delete":        ask(`"eventId":"{event}"`),
	"events listTasks":     ask(`"eventId":"{event}"`),
	"events listTriggers":  ask(`"eventId":"{event}"`),
	"events createTrigger": ask(`"eventId":"{event}","title":"t",` + inWorkspace),
	"events getTrigger":    ask(`"triggerId":"{trigger}"`),
	"events updateTrigger": ask(`"triggerId":"{trigger}","title":"u",` + inWorkspace),
	"events deleteTrigger": ask(`"triggerId":"{trigger}"`),

	"issue search":        ask(team),
	"issue get":           ask(issue),
	"issue create":        ask(team, `"projectId":"{project}","title":"t"`),
	"issue update":        ask(issue, `"title":"u","version":3`),
	"issue workOn":        ask(team, `"issueId":"{subIssue}"`, inWorkspace),
	"issue addLink":       ask(issue, `"url":"https://example.com/x"`),
	"issue removeLink":    ask(issue, `"linkId":"{issueLink}"`),
	"issue addBlocker":    ask(issue, `"blockerId":"{subIssue}"`),
	"issue removeBlocker": ask(issue, `"blockerId":"{issue2}"`),
	"issue history":       ask(issue),

	"machines list":                ask(),
	"machines createEnrolmentCode": ask().failing(several),
	"machines launchAgent":         ask(inWorkspace, `"machineId":"{machine}","kind":"claude-code"`).failing("machine is not connected"),
	"machines stopAgent":           ask(inWorkspace),
	"machines restartAgent":        ask(inWorkspace),

	"memory list": ask(inWorkspace),
	"memory get":  ask(inWorkspace, `"name":"{memory}"`),

	"pano save":    ask(`"id":"{pano}","title":"u","markdown":"m","version":1`),
	"pano edit":    ask(`"id":"{pano}","version":1,"ops":[{"op":"append","text":"x"}]`),
	"pano read":    ask(`"id":"{pano}"`),
	"pano comment": ask(`"id":"{pano}","comment":"c"`),
	"pano attach":  ask(`"id":"{pano}","files":[{"filename":"a.txt","mimeType":"text/plain","data":"aGk="}]`),
	"pano delete":  ask(`"id":"{pano}"`),

	"project search":          ask(team),
	"project get":             ask(team, `"projectId":"{project}"`),
	"project create":          ask(team, `"name":"p {new}"`),
	"project update":          ask(team, `"projectId":"{project}","name":"u {new}","version":1`),
	"project addMilestone":    ask(team, `"projectId":"{project}","name":"m"`),
	"project updateMilestone": ask(team, `"projectId":"{project}","milestoneId":"{milestone}","name":"n","version":1`),
	"project addLink":         ask(team, `"projectId":"{project}","url":"https://example.com/x"`),
	"project removeLink":      ask(team, `"projectId":"{project}","linkId":"{projectLink}"`),

	"skills search": ask(inWorkspace),
	"skills get":    ask(inWorkspace, `"uri":"skill://{skill}"`),

	"task list":               ask(inWorkspace),
	"task listAll":            ask(),
	"task create":             ask(inWorkspace, `"title":"t"`),
	"task get":                ask(onTask),
	"task messages":           ask(onTask),
	"task changes":            ask(`"since":"2024-01-01T00:00:00Z",` + inWorkspace),
	"task reply":              ask(onTask, `"text":"x"`),
	"task followUp":           ask(onTask, `"text":"x"`).failing("assigned to the human"),
	"task respond":            ask(onTask, `"action":"allow"`),
	"task updateStatus":       ask(onTask, `"status":"ongoing"`),
	"task updateSortingOrder": ask(onTask, `"sortOrder":2`),
	"task updateAssignee":     ask(onTask, `"assignee":"human"`),
	"task updateAllowAll":     ask(onTask, `"allowAll":false`),
	"task updateBody":         ask(onTask, `"body":"b"`),
	"task updateSchedule":     ask(onTask, `"title":"u"`),
	"task delete":             ask(onTask),
	"task getAttachment":      ask(onTask, `"attachmentId":"{attachment}"`),

	"webhook eventTypes": ask(),
	"webhook list":       ask(inWorkspace),
	"webhook get":        ask(inWorkspace, `"webhookId":"{webhook}"`),
	"webhook create":     ask(inWorkspace, `"url":"https://hooks.example/x","events":["task.created"]`).failing(several),
	"webhook update":     ask(inWorkspace, `"webhookId":"{webhook}","description":"d"`).failing(several),
	"webhook delete":     ask(inWorkspace, `"webhookId":"{webhook}"`).failing(several),
	"webhook test":       ask(inWorkspace, `"webhookId":"{webhook}"`).failing(several),
	"webhook deliveries": ask(inWorkspace, `"webhookId":"{webhook}"`),

	"workflows list":            ask(),
	"workflows create":          ask(`"name":"wf_{new}"`),
	"workflows get":             ask(`"workflowId":"{workflow}"`),
	"workflows getText":         ask(`"workflowId":"{workflow}"`),
	"workflows update":          ask(`"workflowId":"{workflow}","description":"d"`),
	"workflows delete":          ask(`"workflowId":"{workflow}"`),
	"workflows replaceFromText": ask(`"workflowId":"{workflow}","text":"workflow: {new}"`).failing("naming the start event"),
	"workflows listSteps":       ask(`"workflowId":"{workflow}"`),
	"workflows createStep":      ask(`"workflowId":"{workflow}","eventId":"{event}","title":"t",` + inWorkspace),
	"workflows deleteStep":      ask(`"workflowId":"{workflow}","stepId":"{step}"`),
	"workflows listTasks":       ask(`"workflowId":"{workflow}"`),

	"workspace list":      ask(),
	"workspace create":    ask(`"name":"w-{new}"`),
	"workspace get":       ask(`"id":"{workspace}"`),
	"workspace update":    ask(`"id":"{workspace}","description":"d"`),
	"workspace stats":     ask(`"id":"{workspace}","range":"7d"`),
	"workspace fork":      ask(inWorkspace),
	"workspace mergeFork": ask(inWorkspace).failing("only a fork can be merged"),
}

// offered are the actions the door offers, as "tool action".
func (s *site) offered(a *connected) []string {
	s.t.Helper()
	var listed struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties struct {
						Action struct {
							Enum []string `json:"enum"`
						} `json:"action"`
					} `json:"properties"`
				} `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(s.t, json.Unmarshal([]byte(data(s.say(a, `"method":"tools/list"`))), &listed))
	var out []string
	for _, tool := range listed.Result.Tools {
		if tool.Name != "help" && len(tool.InputSchema.Properties.Action.Enum) == 0 {
			s.t.Errorf("%s names no actions, so none of it is walked", tool.Name)
		}
		for _, action := range tool.InputSchema.Properties.Action.Enum {
			if action != "help" {
				out = append(out, tool.Name+" "+action)
			}
		}
	}
	require.NotEmpty(s.t, out)
	slices.Sort(out)
	return out
}

// data is the message in an answer of the door.
func data(a answer) string {
	if _, after, ok := strings.Cut(a.body, "data: "); ok {
		return strings.TrimSpace(after)
	}
	return a.body
}

// call is one action, and what the tool answered: whether it refused, and the
// text it said.
func (s *site) call(a *connected, key, payload string) (answer, bool) {
	s.t.Helper()
	tool, action, _ := strings.Cut(key, " ")
	got := s.say(a, `"method":"tools/call","params":{"name":"`+tool+`","arguments":{"action":"`+action+`","payload":`+payload+`}}`)
	var said struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if got.status != http.StatusOK || json.Unmarshal([]byte(data(got)), &said) != nil || len(said.Result.Content) == 0 {
		// Two answers from short of the tool would be alike and show nothing.
		s.t.Errorf("%s: the call reached no tool: %d %s", key, got.status, clip(data(got)))
		return answer{status: got.status, body: data(got)}, true
	}
	var text []string
	for _, c := range said.Result.Content {
		text = append(text, c.Text)
	}
	return answer{status: got.status, body: strings.Join(text, "\n")}, said.Result.IsError
}

var (
	place = regexp.MustCompile(`\{(\w+)\}`)
	named int
)

// kinds are the things a payload names.
func (c doorCase) kinds() []string {
	var out []string
	for _, m := range place.FindAllStringSubmatch(c.payload, -1) {
		if m[1] != "new" && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// filled is the payload with each kind's value taken from its own set.
func (c doorCase) filled(t *testing.T, of func(kind string) things) (string, []string) {
	t.Helper()
	var sent []string
	named++
	name := "zqn" + strconv.Itoa(1_000_000+named)
	out := place.ReplaceAllStringFunc(c.payload, func(m string) string {
		kind := m[1 : len(m)-1]
		if kind == "new" {
			sent = append(sent, name)
			return name
		}
		id := of(kind)[kind]
		require.NotEmpty(t, id, "there is no %s", kind)
		sent = append(sent, id)
		return id
	})
	return out, sent
}

func TestEveryActionOfTheAgentDoorHasACase(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	listed := s.offered(s.connect(founder))
	for _, key := range listed {
		if _, ok := door[key]; !ok {
			t.Errorf("%s has no case: say in door_test.go what it names", key)
		}
	}
	for key := range door {
		if !slices.Contains(listed, key) {
			t.Errorf("%s is not offered", key)
		}
	}
}

// An app of somebody outside names each thing of the organization: it is
// answered as about nothing, and nothing changes.
func TestAnOutsidersAppIsAnsweredAsAboutNothing(t *testing.T) {
	s := serve(t)
	founder, outsider := s.signIn(founderTag+"@example.com"), s.signIn(outsiderTag+"@example.org")
	theirs := s.make(founder, founderTag)
	a := s.connect(outsider)
	s.askedAtTheDoor(asking{a: a, founder: founder, p: outsider, keys: s.offered(a),
		mine: func() things { return s.make(outsider, outsiderTag) }}, theirs, secrets(theirs, founderTag))
}

// asking is an app of somebody who is not in founder's organization: a, of p.
// keys are the actions it asks, mine makes a set of p's own things, and also,
// when set, is shown each pair of answers.
type asking struct {
	a          *connected
	founder, p *person
	keys       []string
	mine       func() things
	also       func(key string, theirs bool, got, want answer)
}

// askedAtTheDoor has o name each thing of theirs, which are founder's. Nothing
// of founder's may change, and nothing may be added to it.
func (s *site) askedAtTheDoor(o asking, theirs things, hidden []string) {
	t := s.t
	t.Helper()
	a, founder, p := o.a, o.founder, o.p
	own := o.mine()
	none := missing(theirs)
	var organization []int64
	require.NoError(t, s.DB().Table("addon_authn_members").Where("id = ?", founder.id).Pluck("organization_id", &organization).Error)
	before := s.settled(theirs, founderTag)
	// What is counted from here on was not done before it.
	start := time.Now().Unix()
	time.Sleep(1100 * time.Millisecond)
	for _, key := range o.keys {
		c := door[key]
		kinds := c.kinds()
		if len(kinds) == 0 {
			payload, _ := c.filled(t, nil)
			got, _ := s.call(a, key, payload)
			if h := held(got.body, nil, hidden); h != nil {
				t.Errorf("%s: the answer holds %v: %s", key, h, clip(got.body))
			}
			continue
		}
		for mask := 1; mask < 1<<len(kinds); mask++ {
			// What changes something may change a thing of their own that it
			// names beside another's: each of the two calls then has its own.
			one, two := own, own
			if !reading(key) && mask != 1<<len(kinds)-1 {
				one, two = o.mine(), o.mine()
			}
			from := func(there, own things) func(string) things {
				return func(kind string) things {
					if mask&(1<<slices.Index(kinds, kind)) != 0 {
						return there
					}
					return own
				}
			}
			real, sent := c.filled(t, from(theirs, one))
			fake, unsent := c.filled(t, from(none, two))
			got, _ := s.call(a, key, real)
			want, _ := s.call(a, key, fake)
			if o.also != nil {
				o.also(key, mask&1 != 0, got, want)
			}
			if h := held(got.body, sent, hidden); h != nil {
				t.Errorf("%s, places %b of %v: the answer holds %v: %s", key, mask, kinds, h, clip(got.body))
			}
			if x, y := shape(got, sent), shape(want, unsent); x != y {
				one, other := parted(x, y)
				t.Errorf("%s, places %b of %v:\n  one:   %s\n  other: %s", key, mask, kinds, one, other)
			}
		}
	}
	// And the app is one the door does answer.
	mine := o.mine()
	if got, refused := s.call(a, "workspace get", `{"id":"`+mine["workspace"]+`"}`); refused {
		t.Errorf("the app is not answered about its own workspace: %s", clip(got.body))
	}
	after := s.settled(theirs, founderTag)
	for row := range before {
		// Making a set drops all but the latest invitations, and no action
		// here names one.
		if after[row] == 0 && !strings.HasPrefix(row, "telemetries ") && !strings.HasPrefix(row, "addon_authn_invitations ") {
			t.Errorf("a row of the founder's is gone or changed, of %s", table(row))
		}
	}
	for row, n := range after {
		if before[row] < n && !theirOwn(row, p.id, founder.id, organization[0], start) && !noted(row, p.id) {
			t.Errorf("a row is new among the founder's, of %s", table(row))
		}
	}
}

// noted is the server's note of a call, or of one refused, under the caller's
// own account with the workspace they named. No number anybody is shown counts
// either kind.
func noted(row string, caller int64) bool {
	const called, refused = "action:10 ", "action:118 "
	return strings.HasPrefix(row, "telemetries ") && strings.Contains(row, fmt.Sprintf("user_id:%d ", caller)) &&
		(strings.Contains(row, called) || strings.Contains(row, refused))
}

// reading is whether an action only reads.
func reading(key string) bool {
	_, action, _ := strings.Cut(key, " ")
	for _, verb := range []string{"list", "get", "search", "read", "messages", "changes", "history", "stats", "eventTypes", "deliveries"} {
		if strings.HasPrefix(action, verb) {
			return true
		}
	}
	return false
}

// A member's app is answered what the founder's is, on the organization's
// account.
func TestAMembersAppIsAnsweredAsTheFounders(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, _ := s.member(founder)
	shared := s.make(founder, founderTag)
	his, hers := s.connect(founder), s.connect(member)
	for _, key := range s.offered(his) {
		c := door[key]
		theirs, mine := shared, shared
		if !reading(key) {
			theirs, mine = s.make(founder, founderTag), s.make(founder, founderTag)
		}
		one, sentOne := c.filled(t, func(string) things { return theirs })
		two, sentTwo := c.filled(t, func(string) things { return mine })
		want, failed := s.call(his, key, one)
		if failed != (c.fails != "") || !strings.Contains(want.body, c.fails) && failed {
			t.Errorf("%s: the founder is refused: %v, and the case says %q: %s", key, failed, c.fails, clip(want.body))
		}
		var owned map[string]bool
		if !reading(key) {
			owned = s.ownedBy(member.id)
		}
		got, refused := s.call(hers, key, two)
		if owned != nil {
			for row := range s.ownedBy(member.id) {
				if !owned[row] {
					t.Errorf("%s: a row of the member's own account is there, of %s", key, row)
				}
			}
		}
		if refused != failed {
			t.Errorf("%s: the member is refused: %v: %s", key, refused, clip(got.body))
		}
		a, b := told(answer{status: got.status, body: got.body}, founder, member), told(answer{status: want.status, body: want.body}, founder, member)
		for _, id := range append(sentOne, sentTwo...) {
			a, b = strings.ReplaceAll(a, id, "‹sent›"), strings.ReplaceAll(b, id, "‹sent›")
		}
		if a != b {
			x, y := parted(a, b)
			t.Errorf("%s:\n  one:   %s\n  other: %s", key, x, y)
		}
	}
}

// Once removed, the app a member connected to the account is let in no more.
// One they connect to their own account is an outsider's.
func TestARemovedMembersAppIsRefused(t *testing.T) {
	s := serve(t)
	founder := s.signIn(founderTag + "@example.com")
	member, own := s.member(founder)
	theirs := s.make(founder, founderTag)
	lent := s.connect(member)
	if got, refused := s.call(lent, "workspace get", `{"id":"`+theirs["workspace"]+`"}`); refused {
		t.Fatalf("the member's app before the removal: %s", clip(got.body))
	}
	require.NotEmpty(t, lent.refresh)
	renew := func() answer {
		return s.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {lent.refresh}, "client_id": {lent.client}})
	}
	renewed := renew()
	require.Equal(t, http.StatusOK, renewed.status, "the app's token is not renewed before the removal: %s", renewed.body)
	var tokens struct {
		Refresh string `json:"refresh_token"`
	}
	require.NoError(t, json.Unmarshal([]byte(renewed.body), &tokens))
	if tokens.Refresh != "" {
		lent.refresh = tokens.Refresh
	}
	removed := s.send(founder, request{method: http.MethodDelete, path: "/api/v1/organization/members/" + b62(own.id)})
	require.Less(t, removed.status, 300, removed.body)
	if got := s.say(lent, `"method":"tools/list"`); got.status != http.StatusUnauthorized {
		t.Errorf("the removed member's app: %d %s", got.status, clip(got.body))
	}
	if renew().status == http.StatusOK {
		t.Error("the removed member's app gets a new token")
	}
	a := s.connect(own)
	s.askedAtTheDoor(asking{a: a, founder: founder, p: own, keys: s.offered(a),
		mine: func() things { return s.make(own, memberTag) }}, theirs, secrets(theirs, founderTag))
}

// Where several people work in an account its webhooks are refused to an app
// before anything is looked up, so they are asked for by somebody who is alone
// in their organization.
func TestAnAppOfSomebodyAloneNamesAWebhook(t *testing.T) {
	s := serve(t)
	founder, alone := s.signIn(founderTag+"@example.com"), s.signIn("zqalone@example.org")
	theirs := s.make(founder, founderTag)
	mine := func() things {
		own := s.make(alone, outsiderTag)
		s.leftAlone(alone)
		return own
	}
	mine()
	a := s.connect(alone)
	var keys []string
	for _, key := range s.offered(a) {
		if strings.HasPrefix(key, "webhook ") {
			keys = append(keys, key)
		}
	}
	require.Contains(t, keys, "webhook create")
	created := 0
	s.askedAtTheDoor(asking{a: a, founder: founder, p: alone, keys: keys, mine: mine,
		also: func(key string, theirWorkspace bool, got, _ answer) {
			assert.NotContains(t, got.body, several, key)
			// An address is tried only once the workspace is known to be
			// the caller's.
			if key == "webhook create" && theirWorkspace {
				created++
				assert.Contains(t, got.body, "not found", key)
			}
		}}, theirs, secrets(theirs, founderTag))
	assert.Positive(t, created, "no webhook was asked for on the founder's workspace")
	// On a workspace of one's own the address is tried.
	own := mine()
	got, _ := s.call(a, "webhook create", `{"workspaceId":"`+own["workspace"]+`","url":"https://hooks.example/x","events":["task.created"]}`)
	assert.Contains(t, got.body, "did not verify")
}
