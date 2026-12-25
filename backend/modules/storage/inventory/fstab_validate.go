package inventory

import (
	"bytes"
	"errors"
	"unicode/utf8"
)

// ValidateFstabSyntax reuses the inventory lexer without changing the tolerant
// discovery parser. Reset needs a known complete file, not a partial projection.
// It reads no files, emits no option values and does not rewrite configuration.
func ValidateFstabSyntax(raw []byte) error {
	if len(raw) == 0 || len(raw) > 256*1024 || !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return errors.New("FSTAB_SYNTAX_UNKNOWN")
	}
	lines, err := uciLines(string(raw))
	if err != nil {
		return errors.New("FSTAB_SYNTAX_UNKNOWN")
	}
	section, count := false, 0
	for _, line := range lines {
		tokens, err := uciTokens(line)
		if err != nil {
			return errors.New("FSTAB_SYNTAX_UNKNOWN")
		}
		if len(tokens) == 0 {
			continue
		}
		switch tokens[0] {
		case "package":
			if len(tokens) != 2 || tokens[1] != "fstab" {
				return errors.New("FSTAB_SYNTAX_UNKNOWN")
			}
			section = false
		case "config":
			if len(tokens) != 2 && len(tokens) != 3 || tokens[1] != "mount" && tokens[1] != "global" && tokens[1] != "swap" {
				return errors.New("FSTAB_SYNTAX_UNKNOWN")
			}
			if len(tokens) == 3 && !sectionName.MatchString(tokens[2]) {
				return errors.New("FSTAB_SYNTAX_UNKNOWN")
			}
			section = true
			count++
			if count > 1024 {
				return errors.New("FSTAB_SYNTAX_UNKNOWN")
			}
		case "option", "list":
			if !section || len(tokens) != 3 || !sectionName.MatchString(tokens[1]) {
				return errors.New("FSTAB_SYNTAX_UNKNOWN")
			}
		default:
			return errors.New("FSTAB_SYNTAX_UNKNOWN")
		}
	}
	if count == 0 {
		return errors.New("FSTAB_SYNTAX_UNKNOWN")
	}
	_, err = ParseFstab(raw)
	if err != nil {
		return errors.New("FSTAB_SYNTAX_UNKNOWN")
	}
	return nil
}
