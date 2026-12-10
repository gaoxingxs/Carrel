package remote

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

// Capabilities are negotiated extensions to carrel-phone/1. Existing messages
// keep their original meaning; no extension is enabled merely by upgrading a
// host. Permissions are checked separately from protocol support.
const (
	CapabilityIdentity     = "identity/1"
	CapabilityViews        = "views/1"
	CapabilityMessages     = "messages/1"
	CapabilityTerminalSize = "terminal-size/1"
	CapabilityPushStatus   = "push-status-v1"
)

// HostIdentity is the full fingerprint used to namespace remote records. The
// short ID of an authorized phone is deliberately not used as a host identity.
func HostIdentity(publicKey []byte) string {
	if len(publicKey) != 32 {
		return ""
	}
	sum := sha256.Sum256(publicKey)
	return hex.EncodeToString(sum[:])
}

func newEpoch() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

func protocolCapabilities(host Host) []string {
	caps := []string{CapabilityIdentity, CapabilityPushStatus}
	if host != nil {
		caps = append(caps, CapabilityViews, CapabilityChatStream)
	}
	if _, ok := host.(QuestionHost); ok {
		caps = append(caps, CapabilityQuestions)
	}
	if _, ok := host.(MessageHost); ok {
		caps = append(caps, CapabilityMessages)
	}
	if _, ok := host.(SizeHost); ok {
		caps = append(caps, CapabilityTerminalSize)
	}
	if _, ok := host.(RunTerminalHost); ok {
		caps = append(caps, CapabilityTerminalStream)
	}
	if _, ok := host.(DirectoryHost); ok {
		caps = append(caps, CapabilityDirectory)
	}
	if _, ok := host.(HistoryHost); ok {
		caps = append(caps, CapabilityHistory)
	}
	if _, ok := host.(OperationHost); ok {
		caps = append(caps, CapabilityOperations)
	}
	if _, ok := host.(FilesHost); ok {
		caps = append(caps, CapabilityFiles)
	}
	if _, ok := host.(GitHost); ok {
		caps = append(caps, CapabilityGit)
	}
	return caps
}

func negotiateCapabilities(offered []string, host Host) []string {
	var negotiated []string
	for _, capability := range protocolCapabilities(host) {
		if slices.Contains(offered, capability) {
			negotiated = append(negotiated, capability)
		}
	}
	return negotiated
}

func (p *peer) supports(capability string) bool {
	return slices.Contains(p.capabilities, capability)
}
