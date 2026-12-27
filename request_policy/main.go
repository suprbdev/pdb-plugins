// Command request_policy is a plugin for pdbq and pdbr that requires claims,
// and allows or denies operations by name.
package main

import (
	"github.com/suprbdev/pdbcore/plugin/wasm/guest"
)

var current policy

func init() {
	guest.Register(guest.Plugin{
		Start: func(s guest.Settings) (err error) {
			current, err = newPolicy(s.Strings("required_claims"), s.Strings("allow"), s.Strings("deny"))
			return err
		},
		BeforeRequest: func(q guest.Request) guest.Decision {
			if reason, message := current.check(q); reason != "" {
				return guest.Decision{Reject: true, Reason: reason, Message: message}
			}
			return guest.Decision{}
		},
	})
}

func main() {}
