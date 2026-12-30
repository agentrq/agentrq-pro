// Copyright 2026 Contextual, Inc. https://agentrq.com
// This notice may not be modified or removed.
// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package teamapi

import (
	"bytes"
	"encoding/json"
)

// jsonNull is JSON's null.
var jsonNull = json.RawMessage("null")

// teamTaskFiles is task, a task's JSON as the server sends it, with the link
// of every file, its own and its messages', replaced by team teamID's route
// to it. That route checks the reader's session and the share on every read,
// so a teammate loses the file with the share; the public link would keep
// working. A card draws its message's files by their links, so those change
// with them: the page refuses one that is no link of a file. A list of files or messages that is empty or null is left out,
// as the server leaves it out. task itself is left as it is.
func teamTaskFiles(task map[string]json.RawMessage, teamID int64) (map[string]json.RawMessage, error) {
	out := make(map[string]json.RawMessage, len(task))
	for k, v := range task {
		out[k] = v
	}
	base := "/api/v1/teams/" + id62(teamID) + "/tasks/" + idOf(task) + "/attachments/"
	if err := linkFiles(out, "attachments", base); err != nil {
		return nil, err
	}
	msgs, err := list(out["messages"])
	if err != nil {
		return nil, err
	}
	if msgs == nil {
		delete(out, "messages")
		return out, nil
	}
	for _, m := range msgs {
		links := linksOf(m["attachments"], base)
		if err := linkFiles(m, "attachments", base); err != nil {
			return nil, err
		}
		linkCard(m, links)
	}
	out["messages"], err = json.Marshal(msgs)
	return out, err
}

// withoutFiles is task without its files and messages, for a task whose
// files cannot be read: a file's public link never reaches a team.
func withoutFiles(task map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(task))
	for k, v := range task {
		out[k] = v
	}
	delete(out, "attachments")
	delete(out, "messages")
	return out
}

// teamPanoDoc is doc, a Pano doc's JSON as its owner's doc route sends it,
// as team teamID reads it: without its comments, linked tasks or the
// workspaces that wrote it, and with each file linked by the team's route
// to it and naming no workspace. The public link has no session, so it
// would outlive the share: a list of files that cannot be read is left out.
// doc itself is left as it is.
func teamPanoDoc(doc map[string]json.RawMessage, teamID int64) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(doc))
	for k, v := range doc {
		out[k] = v
	}
	for _, k := range []string{"comments", "tasks", "createdByWorkspaceId", "updatedByWorkspaceId"} {
		delete(out, k)
	}
	base := "/api/v1/teams/" + id62(teamID) + "/pano/" + idOf(doc) + "/files/"
	for _, k := range []string{"files", "attachments"} {
		if linkFiles(out, k, base, "workspaceId") != nil {
			delete(out, k)
		}
	}
	return out
}

// linkFiles sets the url of each file listed at v's key to base and the
// file's id, and leaves out its keys named in drop; an empty or null list is
// left out.
func linkFiles(v map[string]json.RawMessage, key, base string, drop ...string) error {
	files, err := list(v[key])
	if err != nil {
		return err
	}
	if files == nil {
		delete(v, key)
		return nil
	}
	for _, f := range files {
		f["url"], _ = json.Marshal(base + idOf(f))
		for _, k := range drop {
			delete(f, k)
		}
	}
	v[key], err = json.Marshal(files)
	return err
}

// linksOf is, by the link each of files has now, the one linkFiles gives it.
// Files that cannot be read have none: linkFiles refuses them.
func linksOf(files json.RawMessage, base string) map[string]string {
	fs, _ := list(files)
	links := make(map[string]string, len(fs))
	for _, f := range fs {
		var url string
		if _ = json.Unmarshal(f["url"], &url); url != "" {
			links[url] = base + idOf(f)
		}
	}
	return links
}

// linkCard replaces each of links in message m's metadata, where its card
// is, by the link it maps to; without any, the metadata is left as it is.
func linkCard(m map[string]json.RawMessage, links map[string]string) {
	if len(links) == 0 || len(m["metadata"]) == 0 {
		return
	}
	var v any
	d := json.NewDecoder(bytes.NewReader(m["metadata"]))
	// A number stays as the server wrote it, past a float's precision too.
	d.UseNumber()
	_ = d.Decode(&v)
	m["metadata"], _ = json.Marshal(relinked(v, links))
}

// relinked is v, decoded JSON, with each text that is one of links replaced.
func relinked(v any, links map[string]string) any {
	switch t := v.(type) {
	case string:
		if to, ok := links[t]; ok {
			return to
		}
	case []any:
		for i := range t {
			t[i] = relinked(t[i], links)
		}
	case map[string]any:
		for k := range t {
			t[k] = relinked(t[k], links)
		}
	}
	return v
}

// list is raw, a list of objects' JSON; nil when it is absent, null or
// empty.
func list(raw json.RawMessage) ([]map[string]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var out []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil || len(out) == 0 {
		return nil, err
	}
	for i, m := range out {
		if m == nil {
			out[i] = map[string]json.RawMessage{}
		}
	}
	return out, nil
}

// idOf is the id of v's JSON; "" when it has none or it is not a string,
// as the server reads it.
func idOf(v map[string]json.RawMessage) string {
	var id string
	_ = json.Unmarshal(v["id"], &id)
	return id
}

// setOrDrop sets v's key to s, or leaves it out when s is empty.
func setOrDrop(v map[string]json.RawMessage, key, s string) {
	if s == "" {
		delete(v, key)
		return
	}
	v[key], _ = json.Marshal(s)
}
