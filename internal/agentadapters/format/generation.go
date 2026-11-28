package format

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"carrel/internal/i18n"
)

func GenerationJSON(stdout, agent string) (string, error) {
	var result struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
		Subtype string `json:"subtype"`
	}
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		return "", errors.New(i18n.T("The agent returned an invalid response"))
	}
	if result.IsError || (result.Subtype != "" && result.Subtype != "success") {
		return "", fmt.Errorf("%s: %s", agent, GenerationDiagnostic(result.Result))
	}
	return result.Result, nil
}
func GenerationDiagnostic(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 2048 {
		s = strings.ToValidUTF8(s[:2048], "") + "…"
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}
