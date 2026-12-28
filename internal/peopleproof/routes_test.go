// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

//go:build agentrq_qa

package peopleproof

// What each route of the server is about. A route that is not here fails the
// test, and so does a line here that no route has.
//
// A kind names one of a person's things (things_test.go). ids are the kinds
// of the path's parameters, in order; "=x" is a parameter that names no
// object, sent as x. In query and body, {kind} is that thing's id.

type class int

const (
	// ofAccount is a route about the things of the account worked on: a
	// member is answered as the founder, and anybody else as about a thing
	// that is not there.
	ofAccount class = iota
	// ofPerson is about the person who is signed in, whoever's things they
	// work on: their settings, their browser, their own deletion.
	ofPerson
	// ofOperator is the server operator's: nobody of an organization is one.
	ofOperator
	// ofNobody needs no session, or has a credential of its own.
	ofNobody
)

type route struct {
	of    class
	ids   string
	query string
	body  string
	// same says why the founder's request about their own thing answers as
	// one about a missing thing does, so that the case cannot show that the
	// server looked.
	same string
	// blind are the kinds of the places same is about, when not all are.
	blind string
	// also are more requests of the route, naming what this one does not.
	also []route
	// member is why a member of the organization, working on its account, is
	// refused what its founder is answered. "" for a route that answers both.
	member string
	// apart, for a member who is answered but not as much, is all that the two
	// answers differ by.
	apart string
	// whole is what the founder is answered in one place, and short what a
	// member is answered there instead. Nothing else differs.
	whole, short string
	// founderFails is why the founder's request, where a member is refused,
	// does not succeed either. It succeeds everywhere else.
	founderFails string
}

// shortened is a route that answers a member less of one value.
func (r route) shortened(why, whole, short string) route {
	r.member, r.whole, r.short = why, whole, short
	return r
}

var (
	own      = route{of: ofPerson}
	operator = route{of: ofOperator}
	nobody   = route{of: ofNobody}
	// list is a route that names nothing: what it answers is checked for
	// holding anything of another's.
	list = route{}
)

// ids is a route whose path names objects.
func ids(kinds string) route { return route{ids: kinds} }

// with is a route whose request names objects, in its path or its body.
func with(kinds, body string) route { return route{ids: kinds, body: body} }

const (
	ws    = "workspace"
	wt    = "workspace task"
	tm    = "team"
	tmws  = "team teamWorkspace"
	tmpj  = "team project"
	tmis  = "team issue"
	blank = "{}"
	// A webhook's address as each is answered it, of who made it.
	webhookWhole = `"url":"https://‹who›.hooks.example/in/‹who›"`
	webhookShort = `"url":"https://….hooks.example/…"`
)

var routes = map[string]route{
	// The organization's end, which the founder alone brings about; the name
	// asked for here is not its own, so that nothing is deleted.
	"DELETE /api/v1/organization": {body: `{"name":"not its name"}`, member: "only the founder's", founderFails: "the name is not its name"},
	// Who a task's history names.
	"GET /api/v1/workspaces/:id/tasks/:taskID/people": ids(wt),
	// The machine of an account somebody left is let back in by its holder.
	"POST /api/v1/machines/:id/confirm": with("heldMachine", `{"connectedFrom":"192.0.2.1"}`).not("only the account holder's"),
	// The link in a mailing is its own credential.
	"GET /api/v1/email/unsubscribe":          nobody,
	"POST /api/v1/email/unsubscribe":         nobody,
	"GET /admin/v1/email/mailings/":          operator,
	"POST /admin/v1/email/mailings/preview":  operator,
	"POST /admin/v1/email/mailings/test":     operator,
	"PUT /admin/v1/email/mailings/rate":      operator,
	"POST /admin/v1/email/mailings/:id/send": {of: ofOperator, ids: "=1"},
	"POST /admin/v1/email/mailings/:id/stop": {of: ofOperator, ids: "=1"},
	// Signing in.
	"POST /api/v1/auth/refresh/account":                 {of: ofPerson, body: `{"accountId":"{account}"}`},
	"POST /api/v1/auth/invitation":                      {of: ofNobody, body: `{"token":"not-a-token"}`},
	"POST /api/v1/auth/invitation/yes":                  {of: ofNobody, body: `{"token":"not-a-token"}`},
	"GET /api/v1/organizations":                         own,
	"GET /api/v1/organization/invitations":              list.not("an admin's"),
	"POST /api/v1/organization/invitations":             {body: `{"email":"someone@example.net","role":"member"}`, member: "an admin's"},
	"DELETE /api/v1/organization/invitations/:id":       ids("orgInvitation").not("an admin's"),
	"POST /api/v1/organization/invitations/:id/send":    ids("orgInvitation").not("an admin's").fails("it was sent a moment ago"),
	"PUT /api/v1/organization/members/:userId":          with("member", `{"role":"admin"}`).not("an admin's"),
	"DELETE /api/v1/organization/members/:userId":       ids("member").not("an admin's"),
	"GET /api/v1/organization/members/:userId/waiting":  ids("member").not("an admin's"),
	"GET /api/v1/account/paused-tasks":                  list.not("an admin's"),
	"POST /api/v1/account/paused-tasks/start":           {body: `{"taskIds":["{pausedTask}"]}`, member: "an admin's"},
	"GET /api/v1/account/paused-work":                   list.not("an admin's"),
	"POST /api/v1/account/paused-work/start":            {body: `{"triggerIds":["{pausedTrigger}"]}`, member: "an admin's"},
	"GET /api/v1/organization-invitations":              own,
	"POST /api/v1/organization-invitations/open":        {of: ofPerson, body: `{"token":"not-a-token-of-anybody"}`},
	"POST /api/v1/organization-invitations/later":       own,
	"POST /api/v1/organization-invitations/:id/accept":  {of: ofPerson, ids: "myInvitation"},
	"POST /api/v1/organization-invitations/:id/decline": {of: ofPerson, ids: "myInvitation"},
	"GET /api/v1/auth/config":                           nobody,
	"POST /api/v1/auth/root/login":                      nobody,
	"POST /api/v1/auth/refresh":                         own,
	"POST /api/v1/auth/logout":                          own,
	"GET /api/v1/auth/user":                             own,
	"GET /api/v1/auth/google/login":                     nobody,
	"GET /api/v1/auth/google/callback":                  nobody,
	"GET /api/v1/auth/github/login":                     nobody,
	"GET /api/v1/auth/github/callback":                  nobody,
	"GET /api/v1/auth/oauth2/:id/login":                 {of: ofNobody, ids: "=idp"},
	"GET /api/v1/auth/oauth2/:id/callback":              {of: ofNobody, ids: "=idp"},

	// The person's own.
	"GET /api/v1/account/settings":         own,
	"PUT /api/v1/account/settings":         {of: ofPerson, body: `{"display":{"timeFormat":"24h"}}`},
	"GET /api/v1/account/presets":          list,
	"POST /api/v1/account/presets":         {body: `{"name":"mine-$flow","body":"b"}`},
	"PUT /api/v1/account/presets/:name":    {ids: "accountPreset", body: `{"body":"changed"}`},
	"DELETE /api/v1/account/presets/:name": ids("accountPreset"),
	"GET /api/v1/account/export":           own,
	"DELETE /api/v1/account":               {of: ofPerson, body: `{"confirmation":"DELETE ALL MY DATA"}`},
	"GET /api/v1/push/vapid-public-key":    own,
	"GET /api/v1/push/subscription":        {of: ofPerson, query: "endpoint=https://hooks.example/push&workspaceId={workspace}"},
	"POST /api/v1/push/subscribe":          {of: ofPerson, body: `{"endpoint":"https://hooks.example/push","keys":{"p256dh":"p","auth":"a"},"workspaceId":"{workspace}"}`},
	"DELETE /api/v1/push/subscribe":        {of: ofPerson, body: `{"endpoint":"https://hooks.example/push"}`},
	"DELETE /api/v1/push/subscription":     {of: ofPerson, body: `{"endpoint":"https://hooks.example/push","workspaceId":"{workspace}"}`},
	"POST /api/v1/browser/ticket":          own,
	"POST /api/v1/telemetry":               {body: `{"action":"task_opened","workspaceId":"{workspace}"}`, same: "a count is taken without a word of whose"},
	"GET /api/v1/sentry":                   own,

	// The account's lists.
	"GET /api/v1/stats":               {same: "numbers alone: compared before and after instead"},
	"GET /api/v1/stats/latency":       {same: "numbers alone: compared before and after instead"},
	"GET /api/v1/tasks":               list,
	"GET /api/v1/tasks/stats":         {same: "numbers alone: compared before and after instead"},
	"GET /api/v1/tasks/overview":      list,
	"GET /api/v1/workspaces":          list,
	"GET /api/v1/skills":              list,
	"GET /api/v1/events":              list,
	"GET /api/v1/machines":            list,
	"GET /api/v1/pano":                list,
	"GET /api/v1/hooks":               list,
	"GET /api/v1/hooks/registrations": list,
	"GET /api/v1/workflows":           list,
	"GET /api/v1/github":              {same: "nothing is connected", member: "only the account holder connects", apart: `,"installUrl":"[^"]*"`},
	"GET /api/v1/gitlab":              {same: "nothing is connected", member: "only the account holder connects", apart: `,"(writeA|a)uthorizeUrl":"[^"]*"`},
	"GET /api/v1/acp-registry/agents": {same: "no account's"},
	"GET /api/v1/teams":               list,
	"GET /api/v1/invitations":         own,
	"GET /api/v1/organization":        list.but("the paused work is an admin's", `,"pausedWork":\d+,"pausedWorkUrl":"/tasks/paused"`),
	"POST /api/v1/organization":       own,
	"PUT /api/v1/organization":        {body: `{"name":"renamed"}`, member: "an admin's"},
	"GET /api/v1/webhooks/eventTypes": {same: "a catalog"},

	// Workspaces.
	"POST /api/v1/workspaces":                         {body: `{"workspace":{"name":"own new one"}}`},
	"POST /api/v1/workspaces/supervisor":              list,
	"GET /api/v1/workspaces/:id":                      ids(ws),
	"PATCH /api/v1/workspaces/:id":                    with(ws, `{"workspace":{"name":"renamed","description":"d"}}`),
	"DELETE /api/v1/workspaces/:id":                   ids(ws),
	"GET /api/v1/workspaces/:id/token":                ids(ws).but("a member's token names them, and ends with the membership", `"token":"[^"]*"`),
	"GET /api/v1/workspaces/:id/stats":                ids(ws),
	"GET /api/v1/workspaces/:id/stats/latency":        ids(ws),
	"GET /api/v1/workspaces/:id/terminal-text":        ids(ws),
	"GET /api/v1/workspaces/:id/session":              ids(ws),
	"GET /api/v1/workspaces/:id/events":               ids(ws),
	"POST /api/v1/workspaces/:id/archive":             ids(ws),
	"POST /api/v1/workspaces/:id/unarchive":           ids(ws),
	"POST /api/v1/workspaces/:id/reset-id":            with(ws, blank),
	"POST /api/v1/workspaces/:id/forks":               with(ws, `{"name":"a fork"}`),
	"POST /api/v1/workspaces/:id/merge":               with(ws, blank),
	"GET /api/v1/workspaces/:id/memories":             ids(ws),
	"GET /api/v1/workspaces/:id/memories/:name":       ids("workspace memory"),
	"GET /api/v1/workspaces/:id/presets":              ids(ws),
	"POST /api/v1/workspaces/:id/presets":             with(ws, `{"name":"another","body":"b"}`),
	"PUT /api/v1/workspaces/:id/presets/:name":        with("workspace preset", `{"body":"changed"}`),
	"DELETE /api/v1/workspaces/:id/presets/:name":     ids("workspace preset"),
	"GET /api/v1/workspaces/:id/skills":               ids(ws),
	"GET /api/v1/workspaces/:id/skills/:name":         ids("workspace skill"),
	"PATCH /api/v1/workspaces/:id/skills/:name":       with("workspace skill", `{"enabled":false}`),
	"GET /api/v1/workspaces/:id/skills/:name/files/*": ids("workspace skill =SKILL.md"),
	"POST /api/v1/workspaces/:id/skills/:name/give":   with("workspace skill", `{"teamWorkspaceId":"{teamWorkspace}"}`),
	"GET /api/v1/workspaces/:id/git-sync":             ids(ws),
	"PUT /api/v1/workspaces/:id/git-sync":             with(ws, `{"provider":"github","repo":"a/b","branch":"main"}`).not("git sync is set up in one's own account"),
	"DELETE /api/v1/workspaces/:id/git-sync":          ids(ws),
	"PUT /api/v1/workspaces/:id/slack":                with(ws, `{"channelId":"C1","channelName":"c"}`).not("a connection would outlive the membership").fails("Slack was never allowed"),
	"POST /api/v1/workspaces/:id/slack":               with(ws, `{"code":"c","state":"s"}`).not("a connection would outlive the membership").fails("the link is not a real one"),
	"DELETE /api/v1/workspaces/:id/slack":             ids(ws),
	"POST /api/v1/workspaces/:id/agent":               with(ws, `{"machineId":"{machine}","agent":"claude-code"}`),
	"POST /api/v1/workspaces/:id/agent/model":         with(ws, `{"modelId":"m"}`),
	"POST /api/v1/workspaces/:id/agent/effort":        with(ws, `{"effort":"low"}`),
	"POST /api/v1/workspaces/:id/agent/mode":          with(ws, `{"mode":"default"}`),
	"POST /api/v1/workspaces/:id/agent/sign-in":       with(ws, `{"machineId":"{machine}","agent":"claude-code","way":"w"}`).not("only the account holder's").fails("the machine is not connected"),
	"GET /api/v1/workspaces/:id/acp-models":           {ids: ws, query: "agent=claude-code&machineId={machine}", same: "no machine is connected"},

	// Tasks.
	"GET /api/v1/workspaces/:id/tasks":                                   ids(ws),
	"POST /api/v1/workspaces/:id/tasks":                                  with(ws, `{"task":{"createdBy":"human","title":"t","body":"b","assignee":"human","eventId":"{event}","workflowId":"{workflow}"},"panoDocId":"{pano}"}`),
	"GET /api/v1/workspaces/:id/tasks/counts":                            ids(ws),
	"GET /api/v1/workspaces/:id/tasks/:taskID":                           ids(wt),
	"DELETE /api/v1/workspaces/:id/tasks/:taskID":                        ids(wt),
	"GET /api/v1/workspaces/:id/tasks/:taskID/tool-calls":                ids(wt),
	"GET /api/v1/workspaces/:id/tasks/:taskID/plan":                      ids(wt),
	"GET /api/v1/workspaces/:id/tasks/:taskID/attachments/:attachmentID": ids("workspace task attachment"),
	"PATCH /api/v1/workspaces/:id/tasks/:taskID/status":                  with(wt, `{"status":{"value":"completed"}}`),
	"PATCH /api/v1/workspaces/:id/tasks/:taskID/order":                   with(wt, `{"order":{"value":2}}`),
	"PATCH /api/v1/workspaces/:id/tasks/:taskID/assignee":                with(wt, `{"assignee":{"value":"agent"}}`),
	"PATCH /api/v1/workspaces/:id/tasks/:taskID/title":                   with(wt, `{"title":{"value":"renamed"}}`),
	"PATCH /api/v1/workspaces/:id/tasks/:taskID/allow_all":               with(wt, `{"allowAll":{"value":true}}`),
	"PATCH /api/v1/workspaces/:id/tasks/:taskID/workspace":               with(wt, `{"workspace":{"value":"{workspace2}"}}`),
	"PUT /api/v1/workspaces/:id/tasks/:taskID/scheduled":                 with(wt, `{"task":{"title":"s","body":"b","cronSchedule":"0 9 * * *"}}`),
	"POST /api/v1/workspaces/:id/tasks/:taskID/respond":                  with(wt, `{"response":{"action":"allow","text":"ok"}}`),
	"POST /api/v1/workspaces/:id/tasks/:taskID/reply":                    with(wt, `{"reply":{"text":"r"}}`),
	"POST /api/v1/workspaces/:id/tasks/:taskID/fork":                     with(wt, `{"messageId":"{message}"}`),
	"POST /api/v1/workspaces/:id/tasks/:taskID/stop":                     {ids: wt, same: "no agent is connected", blind: "task"},
	"POST /api/v1/workspaces/:id/tasks/:taskID/end-turn":                 {ids: wt, same: "no agent is connected", blind: "task"},
	"POST /api/v1/workspaces/:id/tasks/:taskID/messages/:messageID/send": {ids: "workspace task message", same: "the task is a person's", blind: "message"},
	"POST /api/v1/workspaces/:id/tasks/:taskID/handoff":                  with(wt, `{"agent":"claude-code"}`),
	"POST /api/v1/workspaces/:id/tasks/:taskID/permission":               {ids: wt, body: `{"requestId":"r","behavior":"allow","messageId":"{message}"}`, same: "no agent is waiting", blind: "task message"},
	"POST /api/v1/workspaces/:id/tasks/:taskID/elicitation":              {ids: wt, body: `{"requestId":"r","action":"accept"}`, same: "no agent is waiting", blind: "task"},
	"POST /api/v1/workspaces/:id/tasks/:taskID/a2ui/actions":             with(wt, `{"messageId":"{message}","surfaceId":"s","name":"n","sourceComponentId":"c"}`),

	// Machines and sessions.
	"POST /api/v1/machines/codes":                        list.not("a credential would outlive the membership"),
	"POST /api/v1/machines/enroll":                       nobody,
	"GET /api/v1/machines/:id":                           ids("machine"),
	"PATCH /api/v1/machines/:id":                         with("machine", `{"name":"renamed"}`),
	"DELETE /api/v1/machines/:id":                        ids("machine"),
	"GET /api/v1/machines/:id/sessions":                  ids("machine"),
	"GET /api/v1/machines/:id/custom-agents":             ids("machine"),
	"PUT /api/v1/machines/:id/custom-agents/:agentId":    with("machine =a", `{"name":"a","command":["c"]}`).not("only the account holder's").fails("the machine is not connected"),
	"DELETE /api/v1/machines/:id/custom-agents/:agentId": ids("machine =a"),
	"GET /api/v1/machines/:id/acp-gateway":               ids("machine"),
	"PUT /api/v1/machines/:id/acp-gateway": {ids: "machine", body: `{}`, also: []route{
		// The machine keeps the program, and runs it after a member leaves.
		{ids: "machine", body: `{"program":"own-gateway"}`, member: "only the account holder's", founderFails: "the machine is not connected"},
	}},
	"GET /api/v1/machines/:id/acp-agents":        ids("machine"),
	"GET /api/v1/machines/:id/agent-sign-in":     {ids: "machine", query: "agent=claude-code"},
	"PUT /api/v1/machines/:id/agent-sign-in/key": with("machine", `{"agent":"claude-code","way":"w","key":"k"}`).not("only the account holder's").fails("the machine is not connected"),
	"POST /api/v1/machines/:id/update":           ids("machine"),
	"POST /api/v1/machines/:id/restart":          ids("machine"),
	"POST /api/v1/sessions/:id/restart":          ids("session"),
	"GET /api/v1/sessions/:id":                   ids("session"),
	"DELETE /api/v1/sessions/:id":                ids("session"),
	"POST /api/v1/sessions/:id/interrupt":        ids("session"),
	"POST /api/v1/sessions/:id/terminal/ticket":  ids("session"),

	// Documents and skills.
	"POST /api/v1/pano":                       {body: `{"title":"d","markdown":"see /workspaces/{workspace}/tasks/{task}","files":[]}`, same: "a link in a text is kept as written"},
	"GET /api/v1/pano/:id":                    ids("pano"),
	"PUT /api/v1/pano/:id":                    with("pano", `{"title":"d","markdown":"changed","version":1}`),
	"DELETE /api/v1/pano/:id":                 ids("pano"),
	"GET /api/v1/pano/:id/files/:fileId":      ids("pano panoFile"),
	"POST /api/v1/pano/:id/comments":          with("pano", `{"body":"c"}`),
	"POST /api/v1/pano/:id/attachments":       with("pano", `{"files":[{"filename":"a.txt","mimeType":"text/plain","data":"YQ=="}]}`),
	"POST /api/v1/skills/import":              {body: `{"url":"https://github.com/a/b","workspaceIds":["{workspace}"]}`},
	"GET /api/v1/skills/:name":                ids("skill"),
	"PATCH /api/v1/skills/:name":              with("skill", `{"enabled":false}`),
	"DELETE /api/v1/skills/:name":             ids("skill"),
	"GET /api/v1/skills/:name/files/*":        ids("skill =SKILL.md"),
	"POST /api/v1/github/installations":       {body: `{"code":"c","state":"s"}`, member: "a credential would outlive the membership", founderFails: "the link is not a real one"},
	"DELETE /api/v1/github/installations/:id": {ids: "=1"},
	"POST /api/v1/gitlab/connection":          {body: `{"code":"c","state":"s"}`, member: "a credential would outlive the membership", founderFails: "the link is not a real one"},
	"DELETE /api/v1/gitlab/connection":        list,

	// Events, workflows and hooks.
	"POST /api/v1/events":                                                {body: `{"name":"own-new"}`},
	"GET /api/v1/events/:id":                                             ids("event"),
	"PATCH /api/v1/events/:id":                                           with("event", `{"payloadGuidelines":"g"}`),
	"DELETE /api/v1/events/:id":                                          ids("event"),
	"GET /api/v1/events/:id/tasks":                                       ids("event"),
	"GET /api/v1/events/:id/triggers":                                    ids("event"),
	"POST /api/v1/events/:id/triggers":                                   with("event", `{"workspaceId":"{workspace}","emitEventId":"{event2}","title":"t","body":"b","assignee":"agent"}`),
	"PATCH /api/v1/events/:id/triggers/:triggerID":                       with("event trigger", `{"workspaceId":"{workspace}","emitEventId":"{event2}","title":"t2","body":"b","assignee":"agent"}`),
	"DELETE /api/v1/events/:id/triggers/:triggerID":                      ids("event trigger"),
	"POST /api/v1/workflows":                                             {body: `{"name":"own_flow_$flow","startEventId":"{event}"}`},
	"GET /api/v1/workflows/:id":                                          ids("workflow"),
	"PATCH /api/v1/workflows/:id":                                        with("workflow", `{"startEventId":"{event}"}`),
	"DELETE /api/v1/workflows/:id":                                       ids("workflow"),
	"GET /api/v1/workflows/:id/tasks":                                    ids("workflow"),
	"GET /api/v1/workflows/:id/text":                                     ids("workflow"),
	"PUT /api/v1/workflows/:id/text":                                     with("workflow", `{"text":"nothing","version":"1"}`),
	"GET /api/v1/workflows/:id/steps":                                    ids("workflow"),
	"POST /api/v1/workflows/:id/steps":                                   with("workflow", `{"eventId":"{event}","workspaceId":"{workspace}","emitEventId":"{event2}","title":"t","body":"b","assignee":"agent"}`),
	"PATCH /api/v1/workflows/:id/steps/:stepID":                          with("workflow step", `{"workspaceId":"{workspace}","emitEventId":"{event2}","title":"t","body":"b","assignee":"agent"}`),
	"DELETE /api/v1/workflows/:id/steps/:stepID":                         ids("workflow step"),
	"POST /api/v1/hooks":                                                 {body: "not a module", member: "only the account holder's", founderFails: "the body is no module"},
	"PUT /api/v1/hooks/:id":                                              with("hook", "not a module").not("only the account holder's").fails("the body is no module"),
	"DELETE /api/v1/hooks/:id":                                           ids("hook"),
	"POST /api/v1/hooks/registrations":                                   {body: `{"hookId":"{hook}","name":"own-reg","enabled":true,"inputs":{},"routes":{}}`, member: "a credential would outlive the membership"},
	"GET /api/v1/hooks/registrations/:id":                                ids("registration"),
	"PATCH /api/v1/hooks/registrations/:id":                              with("registration", `{"name":"renamed"}`),
	"DELETE /api/v1/hooks/registrations/:id":                             ids("registration"),
	"POST /api/v1/hooks/registrations/:id/rotateToken":                   ids("registration").not("a credential would outlive the membership"),
	"GET /api/v1/hooks/registrations/:id/deliveries":                     ids("registration"),
	"POST /api/v1/hooks/registrations/:id/deliveries/:deliveryId/replay": {ids: "registration delivery", same: "the delivery kept no request to send again"},
	"POST /api/v1/hooks/in/:id":                                          {of: ofNobody, ids: "registration", body: blank, same: "it takes the registration's own token"},

	// Teams.
	"POST /api/v1/teams":                                                                    {body: `{"name":"own new team"}`},
	"GET /api/v1/teams/:teamId":                                                             ids(tm),
	"PATCH /api/v1/teams/:teamId":                                                           with(tm, `{"name":"renamed","version":$team}`),
	"DELETE /api/v1/teams/:teamId":                                                          {ids: tm, query: "version=$team"},
	"POST /api/v1/teams/:teamId/leave":                                                      with(tm, `{"version":$team}`),
	"GET /api/v1/teams/:teamId/members":                                                     ids(tm).but("it says their own account is elsewhere", `,"elsewhere":true`),
	"DELETE /api/v1/teams/:teamId/members/:userId":                                          {ids: "team teammate", query: "version=$team"},
	"GET /api/v1/teams/:teamId/invitations":                                                 ids(tm),
	"POST /api/v1/teams/:teamId/invitations":                                                with(tm, `{"email":"someone@example.com","version":$team}`).not("people are invited from one's own account"),
	"DELETE /api/v1/teams/:teamId/invitations/:invitationId":                                {ids: "team invitation", query: "version=$team"},
	"GET /api/v1/teams/:teamId/activities":                                                  ids(tm),
	"POST /api/v1/invitations/preview":                                                      {body: `{"token":"not-a-token"}`},
	"POST /api/v1/invitations/accept":                                                       {body: `{"token":"not-a-token"}`, member: "an invitation is accepted in one's own account", founderFails: "the token is nobody's"},
	"POST /api/v1/invitations/:invitationId/accept":                                         {of: ofPerson, ids: "myTeamInvitation"},
	"POST /api/v1/invitations/:invitationId/decline":                                        {of: ofPerson, ids: "myTeamInvitation"},
	"GET /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId":                            ids(tmws),
	"PUT /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId":                            with(tmws, `{"version":$team,"mission":"m","fromWorkspaceId":"{workspace}"}`),
	"GET /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills":                     ids(tmws),
	"POST /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills":                    with(tmws, `{"content":"---\nname: own-skill\ndescription: d\n---\nx\n"}`),
	"POST /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills/import":             with(tmws, `{"url":"https://github.com/a/b"}`),
	"GET /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills/:skillId":            ids("team teamWorkspace teamSkill"),
	"DELETE /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills/:skillId":         ids("team teamWorkspace teamSkill"),
	"GET /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills/:skillId/files/*":    ids("team teamWorkspace teamSkill =SKILL.md"),
	"PUT /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills/:skillId/files/*":    with("team teamWorkspace teamSkill =notes.md", `{"content":"x","version":1}`),
	"DELETE /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/skills/:skillId/files/*": ids("team teamWorkspace teamSkill =notes.md"),
	"GET /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/git-sync":                   ids(tmws),
	"PUT /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/git-sync":                   with(tmws, `{"version":$team,"provider":"github","repo":"a/b"}`).not("git sync is set up in one's own account"),
	"DELETE /api/v1/teams/:teamId/team-workspaces/:teamWorkspaceId/git-sync":                {ids: tmws, query: "version=$team"},
	"GET /api/v1/teams/:teamId/workspaces":                                                  ids(tm),
	"GET /api/v1/teams/:teamId/tasks":                                                       {ids: tm, query: "workspace={teamWorkspaceName}", also: []route{{ids: tm, query: "member={teammate}"}}},
	"GET /api/v1/teams/:teamId/analytics":                                                   {ids: tm, query: "workspace={teamWorkspaceName}"},
	"GET /api/v1/teams/:teamId/tasks/:taskId":                                               ids("team task"),
	"POST /api/v1/teams/:teamId/tasks/:taskId/clone":                                        with("team task", `{"workspaceId":"{workspace}"}`),
	"GET /api/v1/teams/:teamId/tasks/:taskId/attachments/:attachmentId":                     ids("team task attachment"),
	"GET /api/v1/teams/:teamId/pano":                                                        ids(tm),
	"GET /api/v1/teams/:teamId/pano/:docId":                                                 ids("team pano"),
	"GET /api/v1/teams/:teamId/pano/:docId/files/:fileId":                                   ids("team pano panoFile"),
	"GET /api/v1/workspaces/:id/shares":                                                     ids(ws),
	"PUT /api/v1/workspaces/:id/shares/:teamId":                                             with("workspace team", `{"version":$team,"tasks":true}`),
	"DELETE /api/v1/workspaces/:id/shares/:teamId":                                          {ids: "workspace team", query: "version=$team"},
	"GET /api/v1/pano/:id/shares":                                                           ids("pano"),
	"PUT /api/v1/pano/:id/shares/:teamId":                                                   with("pano team", `{"version":$team}`),
	"DELETE /api/v1/pano/:id/shares/:teamId":                                                {ids: "pano team", query: "version=$team"},
	"GET /api/v1/workspaces/:id/team-skills":                                                ids(ws),
	"PUT /api/v1/workspaces/:id/team-skills/:skillId":                                       with("workspace teamSkill", `{"on":false}`),
	"GET /api/v1/workspaces/:id/teammate-memories":                                          ids(ws),
	"PUT /api/v1/workspaces/:id/teammate-memories/:userId":                                  with("workspace teammate", `{"included":false}`),
	"GET /api/v1/workspaces/:id/teammate-memories/:teammateWorkspaceId/memories":            ids("workspace teammateWorkspace"),
	"GET /api/v1/workspaces/:id/teammate-memories/:teammateWorkspaceId/memories/:name":      ids("workspace teammateWorkspace teammateMemory"),

	// Projects and issues.
	"GET /api/v1/teams/:teamId/issue-key":                                      ids(tm),
	"PUT /api/v1/teams/:teamId/issue-key":                                      with(tm, `{"issueKey":"OWN"}`),
	"GET /api/v1/teams/:teamId/projects":                                       ids(tm),
	"POST /api/v1/teams/:teamId/projects":                                      with(tm, `{"name":"new","leadUserId":"{account}"}`),
	"GET /api/v1/teams/:teamId/projects/:projectId":                            ids(tmpj),
	"PATCH /api/v1/teams/:teamId/projects/:projectId":                          with(tmpj, `{"version":$project,"name":"renamed","leadUserId":"{account}"}`),
	"DELETE /api/v1/teams/:teamId/projects/:projectId":                         {ids: tmpj, query: "version=$project"},
	"POST /api/v1/teams/:teamId/projects/:projectId/milestones":                with(tmpj, `{"name":"m2"}`),
	"PATCH /api/v1/teams/:teamId/projects/:projectId/milestones/:milestoneId":  with("team project milestone", `{"version":$milestone,"name":"renamed"}`),
	"DELETE /api/v1/teams/:teamId/projects/:projectId/milestones/:milestoneId": {ids: "team project milestone", query: "version=$milestone"},
	"POST /api/v1/teams/:teamId/projects/:projectId/links":                     with(tmpj, `{"docId":"{pano}"}`),
	"DELETE /api/v1/teams/:teamId/projects/:projectId/links/:linkId":           ids("team project projectLink"),
	"POST /api/v1/teams/:teamId/projects/:projectId/workspaces":                with(tmpj, `{"workspaceId":"{workspace}"}`),
	"DELETE /api/v1/teams/:teamId/projects/:projectId/workspaces/:workspaceId": ids("team project workspace"),
	"GET /api/v1/teams/:teamId/issues":                                         {ids: tm, query: "projectId={project}", also: []route{{ids: tm, query: "parentId={issue}"}, {ids: tm, query: "assignee={account}", same: "no issue is assigned"}, {ids: tm, query: "workedBy={account}"}}},
	"POST /api/v1/teams/:teamId/issues":                                        with(tm, `{"title":"new","projectId":"{project}","milestoneId":"{milestone}","parentId":"{issue}","assigneeUserId":"{account}"}`),
	"GET /api/v1/teams/:teamId/issues/:issueId":                                ids(tmis),
	"PATCH /api/v1/teams/:teamId/issues/:issueId": {ids: tmis, body: `{"version":$issue,"milestoneId":"{milestone}"}`, also: []route{
		{ids: tmis, body: `{"version":$issue,"projectId":"{project}"}`, same: "it is the project it is in"},
		{ids: "team issue2", body: `{"version":$issue2,"parentId":"{issue}"}`},
		{ids: tmis, body: `{"version":$issue,"assigneeUserId":"{account}"}`},
	}},
	"DELETE /api/v1/teams/:teamId/issues/:issueId":                     {ids: tmis, query: "version=$issue"},
	"GET /api/v1/teams/:teamId/issues/:issueId/history":                ids(tmis),
	"POST /api/v1/teams/:teamId/issues/:issueId/work":                  with(tmis, `{"workspaceId":"{workspace}","assignee":"human"}`),
	"DELETE /api/v1/teams/:teamId/issues/:issueId/tasks/:taskId":       ids("team issue issueTask"),
	"POST /api/v1/teams/:teamId/issues/:issueId/links":                 with(tmis, `{"docId":"{pano}"}`),
	"DELETE /api/v1/teams/:teamId/issues/:issueId/links/:linkId":       ids("team issue issueLink"),
	"POST /api/v1/teams/:teamId/issues/:issueId/blockers":              with(tmis, `{"blockerId":"{issue2}"}`),
	"DELETE /api/v1/teams/:teamId/issues/:issueId/blockers/:blockerId": ids("team issue issue2"),

	// Webhooks.
	"GET /api/v1/workspaces/:id/webhooks":                           ids(ws).but("it is read only", `,"readOnly":true`).shortened("a webhook's address can hold its secret", webhookWhole, webhookShort),
	"POST /api/v1/workspaces/:id/webhooks":                          with(ws, `{"url":"https://hooks.example/new","events":["task.created"]}`).not("a webhook would outlive the membership").fails("the address does not answer here"),
	"GET /api/v1/workspaces/:id/webhooks/:webhookId":                ids("workspace webhook").shortened("a webhook's address can hold its secret", webhookWhole, webhookShort),
	"PATCH /api/v1/workspaces/:id/webhooks/:webhookId":              with("workspace webhook", `{"description":"changed"}`).not("a webhook would outlive the membership"),
	"DELETE /api/v1/workspaces/:id/webhooks/:webhookId":             ids("workspace webhook").not("a webhook would outlive the membership"),
	"POST /api/v1/workspaces/:id/webhooks/:webhookId/secret/reveal": ids("workspace webhook").not("a webhook would outlive the membership"),
	"POST /api/v1/workspaces/:id/webhooks/:webhookId/secret/rotate": ids("workspace webhook").not("a webhook would outlive the membership"),
	"POST /api/v1/workspaces/:id/webhooks/:webhookId/test":          ids("workspace webhook").not("a webhook would outlive the membership").fails("the webhook is off"),
	"GET /api/v1/workspaces/:id/webhooks/:webhookId/deliveries":     ids("workspace webhook"),

	// The organization's billing.
	"GET /api/v1/billing":              {same: "nothing is bought", member: "an admin's"},
	"POST /api/v1/billing/refresh":     list.not("an admin's"),
	"POST /api/v1/billing/checkout":    {body: `{"plan":"1","interval":"month","seats":1}`, member: "an admin's", founderFails: "nobody agreed to the terms"},
	"POST /api/v1/billing/portal":      list.not("an admin's").fails("there is no subscription"),
	"GET /api/v1/billing/payment":      {same: "nothing is bought", member: "an admin's"},
	"POST /api/v1/billing/quote":       {body: `{}`, member: "an admin's", founderFails: "there is no subscription"},
	"POST /api/v1/billing/change":      {body: `{}`},
	"POST /api/v1/billing/change/undo": list,

	// The operator's.
	"DELETE /admin/v1/addons/limits/defaults/:kind":            {of: ofOperator, ids: "=1"},
	"DELETE /admin/v1/addons/stripe/plans/:id":                 {of: ofOperator, ids: "=1"},
	"DELETE /admin/v1/admins/:id":                              {of: ofOperator, ids: "=1"},
	"DELETE /admin/v1/hooks/:id":                               {of: ofOperator, ids: "=1"},
	"GET /admin/v1/addons/limits/defaults":                     operator,
	"GET /admin/v1/addons/limits/defaults/:kind/preview":       {of: ofOperator, ids: "=1"},
	"GET /admin/v1/addons/limits/plans/:plan":                  {of: ofOperator, ids: "=1"},
	"GET /admin/v1/addons/limits/plans/:plan/:kind/preview":    {of: ofOperator, ids: "=1 =1"},
	"GET /admin/v1/addons/limits/plans/:plan/impact":           {of: ofOperator, ids: "=1"},
	"GET /admin/v1/addons/stripe/canceled":                     operator,
	"GET /admin/v1/addons/stripe/canceled/:id/contents":        {of: ofOperator, ids: "=1"},
	"GET /admin/v1/addons/stripe/free":                         operator,
	"GET /admin/v1/addons/stripe/plans":                        operator,
	"GET /admin/v1/admins":                                     operator,
	"GET /admin/v1/configuration-histories":                    operator,
	"GET /admin/v1/configurations":                             operator,
	"GET /admin/v1/email":                                      operator,
	"GET /admin/v1/hooks":                                      operator,
	"GET /admin/v1/license":                                    operator,
	"GET /admin/v1/oidc":                                       operator,
	"GET /admin/v1/session":                                    operator,
	"PATCH /admin/v1/hooks/:id":                                {of: ofOperator, ids: "=1"},
	"POST /admin/v1/addons/stripe/free/find":                   operator,
	"POST /admin/v1/addons/stripe/plans":                       operator,
	"POST /admin/v1/addons/stripe/undecided":                   operator,
	"POST /admin/v1/admins":                                    operator,
	"POST /admin/v1/configuration-histories/:version/rollback": {of: ofOperator, ids: "=1"},
	"POST /admin/v1/email/test":                                operator,
	"POST /admin/v1/hooks":                                     operator,
	"POST /admin/v1/login-icons":                               operator,
	"PUT /admin/v1/addons/limits/defaults":                     operator,
	"PUT /admin/v1/addons/limits/defaults/:kind":               {of: ofOperator, ids: "=1"},
	"PUT /admin/v1/addons/limits/plans/:plan":                  {of: ofOperator, ids: "=1"},
	"PUT /admin/v1/addons/stripe/free":                         operator,
	"PUT /admin/v1/addons/stripe/plans/:id":                    {of: ofOperator, ids: "=1"},
	"PUT /admin/v1/configurations/:key":                        {of: ofOperator, ids: "=1"},
	"PUT /admin/v1/oidc":                                       operator,
	"PUT /admin/v1/hooks/:id":                                  {of: ofOperator, ids: "=1"},

	// What needs no session.
	"GET /*": {of: ofNobody, ids: "=1"},
	"GET /a2ui/v1_0/catalogs/agentrq/catalog.json": nobody,
	"GET /api/v1/public/addons/lister/routes":      nobody,
	"GET /auth/admin/config":                       nobody,
	"GET /auth/admin/oidc/callback":                nobody,
	"GET /auth/admin/oidc/login":                   nobody,
	"GET /storage/*":                               {of: ofNobody, ids: "=1"},
	"POST /api/v1/public/addons/stripe/webhook":    nobody,
	"POST /auth/admin/login":                       nobody,
	"POST /auth/admin/logout":                      nobody,
}

// fails is the route with why the founder does not succeed either.
func (r route) fails(why string) route { r.founderFails = why; return r }

// not is the route, refused to a member.
func (r route) not(why string) route { r.member = why; return r }

// but is the route, answered to a member with apart left out.
func (r route) but(why, apart string) route { r.member, r.apart = why, apart; return r }
