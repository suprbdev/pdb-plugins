package main

func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }
func isLower(c byte) bool { return c >= 'a' && c <= 'z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// margins returns the number of underscores name starts and ends with, which
// every style keeps: _id and id are different columns.
func margins(name string) (start, end int) {
	for start < len(name) && name[start] == '_' {
		start++
	}
	for end < len(name)-start && name[len(name)-1-end] == '_' {
		end++
	}
	return start, end
}

// camel returns name in lowerCamelCase. A name without an underscore between
// words is left alone. So is an underscore between two digits, which keeps
// v1_2 apart from v12.
func camel(name string) string {
	start, end := margins(name)
	body := name[start : len(name)-end]
	words, lower := false, false
	for i := 0; i < len(body); i++ {
		words = words || body[i] == '_'
		lower = lower || isLower(body[i])
	}
	if !words {
		return name
	}
	out := append(make([]byte, 0, len(name)), name[:start]...)
	up := false
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == '_' {
			if isDigit(body[i-1]) && isDigit(body[i+1]) {
				out = append(out, c)
			}
			up = true
			continue
		}
		switch {
		case up && isLower(c):
			c -= 'a' - 'A'
		case !up && !lower && isUpper(c):
			c += 'a' - 'A'
		}
		up = false
		out = append(out, c)
	}
	return string(append(out, name[len(name)-end:]...))
}

// snake returns name in snake_case.
func snake(name string) string { return separate(name, '_') }

// kebab returns name in kebab-case.
func kebab(name string) string { return separate(name, '-') }

// separate returns name in lower case with sep between its words. A run of
// capitals is one word: HTTPServer is http_server.
func separate(name string, sep byte) string {
	start, end := margins(name)
	body := name[start : len(name)-end]
	out := append(make([]byte, 0, len(name)+4), name[:start]...)
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c == '_' {
			out = append(out, sep)
			continue
		}
		if isUpper(c) {
			after := i > 0 && (isLower(body[i-1]) || isDigit(body[i-1]))
			before := i > 0 && isUpper(body[i-1]) && i+1 < len(body) && isLower(body[i+1])
			if after || before {
				out = append(out, sep)
			}
			c += 'a' - 'A'
		}
		out = append(out, c)
	}
	return string(append(out, name[len(name)-end:]...))
}
