package render

// IsJSSpace reports whether r matches \s in a JavaScript regular expression (Go's regexp \s matches fewer
// characters: no no-break space, no Unicode spaces).
func IsJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// splitSpaceDash is String.prototype.split(/[\s-]+/): empty strings stay at the ends.
func splitSpaceDash(s string) []string {
	return jsSplit(s, func(r rune) bool { return r == '-' || IsJSSpace(r) })
}

// splitSpace is split(/\s+/).filter(Boolean): the words of running text.
func splitSpace(s string) []string {
	var out []string
	for _, w := range jsSplit(s, IsJSSpace) {
		if w != "" {
			out = append(out, w)
		}
	}
	return out
}

// jsSplit splits on runs of separator characters, keeping an empty string before a leading run and after a trailing
// one, as a JavaScript split on a regular expression of the form /[...]+/ does.
func jsSplit(s string, sep func(rune) bool) []string {
	var out []string
	start := 0
	inSep := false
	for i, r := range s {
		if sep(r) {
			if !inSep {
				out = append(out, s[start:i])
				inSep = true
			}
			continue
		}
		if inSep {
			start = i
			inSep = false
		}
	}
	if inSep {
		out = append(out, "")
	} else {
		out = append(out, s[start:])
	}
	return out
}
