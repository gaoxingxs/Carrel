package desktop

import "agentdesk/internal/i18n"

// T is s, English, in the language chosen in Settings.
func T(s string) string { return i18n.T(s) }

// Tf formats the translation of format.
func Tf(format string, args ...any) string { return i18n.Tf(format, args...) }

// agentCustom is the agent of a program named by hand.
const agentCustom = "Custom"

// agentLabel is how an agent is named: its own name, or Custom's in the
// language chosen.
func agentLabel(name string) string {
	if name == agentCustom {
		return T(agentCustom)
	}
	return name
}

// agentID is the agent an agentLabel names.
func agentID(label string) string {
	if label == T(agentCustom) {
		return agentCustom
	}
	return label
}

func agentLabels() []string {
	out := make([]string, len(agentNames))
	for i, n := range agentNames {
		out[i] = agentLabel(n)
	}
	return out
}
