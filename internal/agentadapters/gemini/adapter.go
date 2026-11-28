package gemini

import (
	"strings"

	"carrel/internal/agentapi"
)

func Adapter() agentapi.Adapter {
	return agentapi.Adapter{
		ID:      "gemini",
		Name:    "Gemini CLI",
		Retired: true,
		Launch: agentapi.Launch{Program: "gemini", AddDir: "", Brief: "", Resume: []string{"--resume"}, SessionFlag: "", Executables: []string{"gemini"}, Packages: []string{"@google/gemini-cli/"}, PrintFlag: "-p", ContinueFlag: "-c", ResumeCommand: "", Prompt: func(s string) []string { return []string{"--", s} }, ExtraDirs: func(d []string) []string {
			if len(d) == 0 {
				return nil
			}
			return []string{"--include-directories", strings.Join(d, ",")}
		}},
	}
}
