package web

// Who does a dashboard action: the person of the session, for the audit log and the "web:<name>" actor strings.

import (
	"net/http"

	"aam/internal/store"
)

// webActorPrefix starts the actor string of a person in config_changes, decisions and run details.
const webActorPrefix = "web:"

// actorOf is the logged-in person of r as an audit actor. It has no name when no session passed a role wrapper.
func actorOf(r *http.Request) store.Actor {
	c, _ := claimsOf(r.Context())
	return store.Actor{Kind: store.ActorWeb, ID: c.UserID, Name: c.Name, Role: c.Role, Remote: remoteHost(r)}
}

// actorString is "web:<name>" of the logged-in person.
func actorString(r *http.Request) string { return webActorPrefix + actorOf(r).Name }
