package main

import (
	"strings"
	"testing"
)

func TestStyles(t *testing.T) {
	for _, tc := range []struct{ name, camel, snake, kebab string }{
		{"", "", "", ""},
		{"id", "id", "id", "id"},
		{"full_name", "fullName", "full_name", "full-name"},
		{"fullName", "fullName", "full_name", "full-name"},
		{"postsByAuthorId", "postsByAuthorId", "posts_by_author_id", "posts-by-author-id"},
		{"USER_ID", "userId", "user_id", "user-id"},
		{"URL", "URL", "url", "url"},
		{"userURL", "userURL", "user_url", "user-url"},
		{"HTTPServer", "HTTPServer", "http_server", "http-server"},
		{"Order_Line", "OrderLine", "order_line", "order-line"},
		{"_id", "_id", "_id", "_id"},
		{"__a_b__", "__aB__", "__a_b__", "__a-b__"},
		{"_", "_", "_", "_"},
		{"___", "___", "___", "___"},
		{"a__b", "aB", "a__b", "a--b"},
		{"address_2", "address2", "address_2", "address-2"},
		{"v1_2", "v1_2", "v1_2", "v1-2"},
		{"line2Text", "line2Text", "line2_text", "line2-text"},
		{"prénom_usuel", "prénomUsuel", "prénom_usuel", "prénom-usuel"},
		{"with space_x", "with spaceX", "with space_x", "with space-x"},
	} {
		for _, s := range []struct {
			style string
			f     style
			want  string
		}{{"camel", camel, tc.camel}, {"snake", snake, tc.snake}, {"kebab", kebab, tc.kebab}} {
			got := s.f(tc.name)
			if got != s.want {
				t.Errorf("%s(%q) = %q, want %q", s.style, tc.name, got, s.want)
			}
			if again := s.f(got); again != got {
				t.Errorf("%s(%q) = %q: a second time changes it", s.style, got, again)
			}
		}
	}
}

func TestParseStyle(t *testing.T) {
	styles := map[string]style{"camel": camel, "snake": snake, "keep": keep}
	if s, err := parseStyle("fields", "keep", styles); err != nil || s("a_b") != "a_b" {
		t.Errorf("keep: %v", err)
	}
	if _, err := parseStyle("fields", "kebab", styles); err == nil || err.Error() != `fields: "kebab" is not camel, snake or keep` {
		t.Errorf("got %v", err)
	}
	styles["kebab"] = kebab
	if _, err := parseStyle("paths", "", styles); err == nil || !strings.Contains(err.Error(), "kebab, camel, snake or keep") {
		t.Errorf("got %v", err)
	}
}

func FuzzStyles(f *testing.F) {
	for _, s := range []string{"", "_", "a_", "_a_b1_2__", "HTTPServer", "é_É"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, style := range []style{camel, snake, kebab} {
			if got := style(s); (got == "") != (s == "") {
				t.Errorf("%q became %q", s, got)
			}
		}
	})
}
