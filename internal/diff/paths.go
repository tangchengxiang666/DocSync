package diff

import "strings"

// TemplatePath normalizes path params to {} for endpoint matching.
func TemplatePath(path string) string {
	var b strings.Builder
	i := 0
	for i < len(path) {
		if path[i] == '{' {
			j := i + 1
			for j < len(path) && path[j] != '}' {
				j++
			}
			if j < len(path) {
				b.WriteString("{}")
				i = j + 1
				continue
			}
		}
		b.WriteByte(path[i])
		i++
	}
	return b.String()
}