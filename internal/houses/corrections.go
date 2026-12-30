package houses

// The upstream snapshot misses the architects of Lakhta Center. This
// correction is for that precise row, and never replaces supplied upstream
// information. Its provenance is recorded in dataset/README.md.
func completeArchitect(house *House) {
	if house.Architect == nil && house.Address == "Лахтинский проспект2 к3" && house.ID() == "ed4da3b9acde8aac" {
		house.Architect = optional("RMJM, Горпроект")
	}
}
