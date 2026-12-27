package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/suprbdev/pdbcore/plugin/wasm/guest"
)

// The reasons of a refusal.
const (
	missingClaim = "missing_claim"
	notAllowed   = "not_allowed"
)

// operationTypes are the types of operations: those of GraphQL for pdbq, and
// HTTP methods for pdbr.
var operationTypes = []string{"query", "mutation", "subscription", "GET", "POST", "PUT", "PATCH", "DELETE"}

type policy struct {
	claims      []string
	allow, deny []rule
}

// rule matches operations of one type, or of any when typ is empty, by their
// target.
type rule struct {
	typ, target string
}

func newPolicy(claims, allow, deny []string) (policy, error) {
	p := policy{claims: claims}
	if len(claims)+len(allow)+len(deny) == 0 {
		return p, errors.New("set required_claims, allow or deny")
	}
	if slices.Contains(claims, "") {
		return p, errors.New("required_claims: empty name")
	}
	var err error
	if p.allow, err = parseRules("allow", allow); err != nil {
		return p, err
	}
	p.deny, err = parseRules("deny", deny)
	return p, err
}

func parseRules(setting string, texts []string) ([]rule, error) {
	rules := make([]rule, len(texts))
	for i, text := range texts {
		typ, target, ok := strings.Cut(text, ":")
		if !ok || typ == "" || target == "" {
			return nil, fmt.Errorf("%s: %q is not TYPE:TARGET, such as mutation:createUser or DELETE:*", setting, text)
		}
		if typ == "*" {
			typ = ""
		} else if !slices.Contains(operationTypes, typ) {
			return nil, fmt.Errorf("%s: %q: the type is not * or one of %s", setting, text, strings.Join(operationTypes, ", "))
		}
		rules[i] = rule{typ, target}
	}
	return rules, nil
}

// check returns why q is refused, or an empty reason. Every target must be
// allowed. __typename always is: it reveals nothing, and clients send it to
// see whether the server is up.
func (p policy) check(q guest.Request) (reason, message string) {
	for _, c := range p.claims {
		if q.Claims[c] == "" {
			return missingClaim, "the claim " + c + " is required"
		}
	}
	typ := q.Type
	if typ == "HEAD" {
		typ = "GET"
	}
	for _, target := range q.Targets {
		if target == "__typename" {
			continue
		}
		if matchAny(p.deny, typ, target) || (len(p.allow) > 0 && !matchAny(p.allow, typ, target)) {
			return notAllowed, typ + " " + target + " is not allowed"
		}
	}
	return "", ""
}

func matchAny(rules []rule, typ, target string) bool {
	for _, r := range rules {
		if (r.typ == "" || r.typ == typ) && glob(r.target, target) {
			return true
		}
	}
	return false
}

// glob reports whether s matches pattern, in which * stands for any
// characters.
func glob(pattern, s string) bool {
	first, rest, star := strings.Cut(pattern, "*")
	if !star {
		return pattern == s
	}
	if !strings.HasPrefix(s, first) {
		return false
	}
	s = s[len(first):]
	for {
		part, more, star := strings.Cut(rest, "*")
		if !star {
			return strings.HasSuffix(s, part)
		}
		i := strings.Index(s, part)
		if i < 0 {
			return false
		}
		s, rest = s[i+len(part):], more
	}
}
