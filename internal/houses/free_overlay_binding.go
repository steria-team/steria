package houses

import (
	"crypto/sha256"
	"encoding/hex"
)

// LegacyDatasetSHA256 binds versioned free facts to the actual embedded
// historical snapshot, without changing legacy records or lookup behavior.
func LegacyDatasetSHA256() string {
	return embeddedDatasetDigest
}

var embeddedDatasetDigest = func() string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}()
