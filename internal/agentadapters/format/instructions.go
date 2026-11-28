package format

import "strings"

func AppendInstructions(argv []string, text string, configured *bool) []string {
	for _, arg := range argv {
		if strings.HasPrefix(arg, "--append-system-prompt") {
			return nil
		}
	}
	return []string{"--append-system-prompt", text}
}
