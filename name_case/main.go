// Command name_case is a plugin for pdbq and pdbr that changes the case of
// field names and REST paths.
package main

import (
	"fmt"

	"github.com/suprbdev/pdbcore/inflect"
	"github.com/suprbdev/pdbcore/plugin/wasm/guest"
)

type style func(string) string

func keep(name string) string { return name }

var fields, paths style

func init() {
	guest.Register(guest.Plugin{
		Start: func(s guest.Settings) (err error) {
			if fields, err = parseStyle("fields", s.String("fields"), map[string]style{"camel": camel, "snake": snake, "keep": keep}); err != nil {
				return err
			}
			paths, err = parseStyle("paths", s.String("paths"), map[string]style{"camel": camel, "snake": snake, "kebab": kebab, "keep": keep})
			return err
		},
		Inflect: func(kind inflect.Kind, _ inflect.Input, name string) string {
			if kind == "resource_path" || kind == "rpc_name" {
				return paths(name)
			}
			return fields(name)
		},
	})
}

func parseStyle(setting, name string, styles map[string]style) (style, error) {
	if s := styles[name]; s != nil {
		return s, nil
	}
	known := "camel, snake or keep"
	if styles["kebab"] != nil {
		known = "kebab, " + known
	}
	return nil, fmt.Errorf("%s: %q is not %s", setting, name, known)
}

func main() {}
