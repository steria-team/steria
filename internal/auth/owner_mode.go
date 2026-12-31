package auth

import "os"

// OwnerOnlyEnabled is the single shipped privacy-mode decision. The staged
// legacy OWNER_ONLY_ENABLED value may have been false during rollout; it is
// deliberately not an activation dependency. Only the explicitly named
// break-glass flag, with exactly "true", restores compatibility mode.
func OwnerOnlyEnabled() bool {
	return os.Getenv("OWNER_ONLY_EMERGENCY_OFF") != "true"
}
