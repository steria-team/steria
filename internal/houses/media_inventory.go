package houses

// InventoryPhotoHouses returns bounded exact compiled catalog associations
// for selected media IDs, without scanning unbounded dynamic storage or
// resolving a fuzzy address. Only the canonical ByID row is eligible.
func (index *Index) InventoryPhotoHouses(ids map[string]bool, maxScan, maxBindings int) (map[string][]House, bool) {
	out := map[string][]House{}
	if index == nil || maxScan < 1 || maxBindings < 1 || len(index.entries) > maxScan {
		return out, false
	}
	for _, item := range index.entries {
		h := item.house
		if h.Photo == nil || !ids[h.Photo.ID] || index.byID[h.ID()] != item {
			continue
		}
		rows := out[h.Photo.ID]
		if len(rows) <= maxBindings {
			out[h.Photo.ID] = append(rows, h)
		}
	}
	return out, true
}
