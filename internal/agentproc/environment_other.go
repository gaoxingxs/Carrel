//go:build !windows && !darwin && !linux

package agentproc

func EnvironmentValue(int, string) string { return "" }
