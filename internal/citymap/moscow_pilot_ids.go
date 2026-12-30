package citymap

import "os"

// Pinned manifest doc/msk-yandex-pilot-10.json SHA256
// 65e3614003f7b2d3d5f3c9dd7a9059e353c7a894f70b56cf5f5cedf958e2f374.
// Owner-approved fixed sample; no expansion through request parameters or
// changing the configured count. Text and photo share these identical IDs.
func moscowPilotAllowed(id string) bool {
	switch id {
	case "msk-osm-way-128945764", "msk-osm-way-49494822", "msk-osm-way-52475408", "msk-osm-way-30858316", "msk-osm-way-28825334", "msk-osm-way-242682019", "msk-osm-way-373408377", "msk-osm-relation-7418774", "msk-osm-way-31543864", "msk-osm-way-486209100":
		return true
	}
	return false
}

const moscowFactReserveMilliRub = 3000
const moscowPhotoReserveMilliRub = 1000
const moscowTotalReserveMilliRub = 40000

func (r *Research) moscowReservedMilliRub() int {
	return moscowFactReserveMilliRub*len(r.db.MoscowReservations) + moscowPhotoReserveMilliRub*len(r.db.MoscowPhotoReservations)
}

// Each pilot flag can independently be disabled. The old paid purpose
// operation must not bypass the shared budget while either pilot is active.
func moscowPhotoPilotEnabled() bool { return os.Getenv("MAP_YANDEX_PHOTO_DISCOVERY_ENABLED") == "true" }
func (r *Research) moscowPaidPilotEnabled() bool {
	return r != nil && (r.moscowEnabled || moscowPhotoPilotEnabled())
}
