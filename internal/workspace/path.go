package workspace

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func validatePath(path string) error {
	if path == "" || len(path) > 4096 || !utf8.ValidString(path) {
		return ErrUnsafePath
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." || part == ".." || strings.TrimRight(part, " .") != part ||
			strings.ContainsAny(part, "\\:<>\"|?*") || strings.ContainsFunc(part, func(r rune) bool { return r < 32 }) {
			return ErrUnsafePath
		}
		stem, _, _ := strings.Cut(part, ".")
		stem = strings.ToUpper(strings.TrimRight(stem, " "))
		switch stem {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return ErrUnsafePath
		}
		for _, prefix := range []string{"COM", "LPT"} {
			if suffix, found := strings.CutPrefix(stem, prefix); found &&
				strings.Contains(" 1 2 3 4 5 6 7 8 9 ¹ ² ³ ", " "+suffix+" ") {
				return ErrUnsafePath
			}
		}
	}
	return nil
}

func pathError(op string, err error) error { return fmt.Errorf("%s: %w", op, err) }
