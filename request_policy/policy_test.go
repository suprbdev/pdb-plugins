package main

import (
	"strings"
	"testing"

	"github.com/suprbdev/pdbcore/plugin/wasm/guest"
)

func TestCheck(t *testing.T) {
	p, err := newPolicy([]string{"tenant"}, []string{"query:*", "mutation:create*", "GET:*", "*:rpc/feed"}, []string{"query:allSecrets", "GET:audit*"})
	if err != nil {
		t.Fatal(err)
	}
	tenant := map[string]string{"tenant": "7"}
	for _, tc := range []struct {
		name   string
		q      guest.Request
		reason string
	}{
		{"allowed", guest.Request{Type: "query", Targets: []string{"allUsers"}, Claims: tenant}, ""},
		{"no claim", guest.Request{Type: "query", Targets: []string{"allUsers"}}, missingClaim},
		{"empty claim", guest.Request{Type: "query", Targets: []string{"allUsers"}, Claims: map[string]string{"tenant": ""}}, missingClaim},
		{"no claim for __typename", guest.Request{Type: "query", Targets: []string{"__typename"}}, missingClaim},
		{"denied", guest.Request{Type: "query", Targets: []string{"allSecrets"}, Claims: tenant}, notAllowed},
		{"one of several denied", guest.Request{Type: "query", Targets: []string{"allUsers", "allSecrets"}, Claims: tenant}, notAllowed},
		{"wildcard", guest.Request{Type: "mutation", Targets: []string{"createUser"}, Claims: tenant}, ""},
		{"not in allow", guest.Request{Type: "mutation", Targets: []string{"deleteUserById"}, Claims: tenant}, notAllowed},
		{"another type", guest.Request{Type: "subscription", Targets: []string{"listen"}, Claims: tenant}, notAllowed},
		{"introspection", guest.Request{Type: "mutation", Targets: []string{"__typename"}, Claims: tenant}, ""},
		{"nothing selected", guest.Request{Type: "mutation", Claims: tenant}, ""},
		{"HEAD as GET", guest.Request{Type: "HEAD", Targets: []string{"users"}, Claims: tenant}, ""},
		{"HEAD denied as GET", guest.Request{Type: "HEAD", Targets: []string{"audit_log"}, Claims: tenant}, notAllowed},
		{"any type", guest.Request{Type: "POST", Targets: []string{"rpc/feed"}, Claims: tenant}, ""},
	} {
		if reason, message := p.check(tc.q); reason != tc.reason || (reason == "") != (message == "") {
			t.Errorf("%s: got %q %q, want %q", tc.name, reason, message, tc.reason)
		}
	}
	p, err = newPolicy(nil, nil, []string{"mutation:*"})
	if err != nil {
		t.Fatal(err)
	}
	if reason, _ := p.check(guest.Request{Type: "query", Targets: []string{"allUsers"}}); reason != "" {
		t.Error("deny alone refuses other operations")
	}
	if _, message := p.check(guest.Request{Type: "mutation", Targets: []string{"createUser"}}); message != "mutation createUser is not allowed" {
		t.Errorf("message = %q", message)
	}
}

func TestSettings(t *testing.T) {
	for _, tc := range []struct {
		claims, allow, deny []string
		want                string
	}{
		{nil, nil, nil, "set required_claims, allow or deny"},
		{[]string{""}, nil, nil, "required_claims: empty name"},
		{nil, []string{"createUser"}, nil, `allow: "createUser" is not TYPE:TARGET`},
		{nil, nil, []string{"DELETE:"}, `deny: "DELETE:" is not TYPE:TARGET`},
		{nil, nil, []string{"delete:users"}, "the type is not * or one of"},
		{nil, []string{"HEAD:users"}, nil, "the type is not * or one of"},
	} {
		if _, err := newPolicy(tc.claims, tc.allow, tc.deny); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v %v %v: got %v, want %q", tc.claims, tc.allow, tc.deny, err, tc.want)
		}
	}
}

func TestGlob(t *testing.T) {
	for _, tc := range []struct {
		pattern, s string
		want       bool
	}{
		{"a", "a", true}, {"a", "ab", false}, {"*", "", true}, {"a*", "ab", true}, {"a*", "ba", false}, {"*b", "ab", true}, {"*b", "ba", false},
		{"a*b*c", "aXbYc", true}, {"a*b*c", "aXcYb", false}, {"ab*ba", "aba", false}, {"a*a*a", "aa", false}, {"rpc/*", "rpc/feed", true},
	} {
		if got := glob(tc.pattern, tc.s); got != tc.want {
			t.Errorf("glob(%q, %q) = %v", tc.pattern, tc.s, got)
		}
	}
}
