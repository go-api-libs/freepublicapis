// Package comment turns a description from a generator's input into a Go doc comment.
package comment

import "strings"

// Go is text as a Go doc comment: each line of it after "// ", or "" for text that is only whitespace. Newlines are
// Unix newlines, whatever text used. The indentation the lines after the first share is removed, as a docstring has it,
// so that the prose does not become a code block of the doc comment; a line indented beyond the rest keeps the
// difference.
func Go(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}

	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	lines := dedent(strings.Split(text, "\n"))
	for i, line := range lines {
		lines[i] = "// " + line
	}

	return strings.Join(lines, "\n")
}

// dedent removes the indentation lines after the first share, keeping what a line has beyond it.
func dedent(lines []string) []string {
	common := -1

	for _, line := range lines[1:] {
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed == "" {
			continue
		}

		if indent := len(line) - len(trimmed); common < 0 || indent < common {
			common = indent
		}
	}

	if common <= 0 {
		return lines
	}

	for i := 1; i < len(lines); i++ {
		if len(lines[i]) >= common {
			lines[i] = lines[i][common:]
		} else {
			lines[i] = strings.TrimLeft(lines[i], " \t")
		}
	}

	return lines
}
