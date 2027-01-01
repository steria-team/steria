package pictures

// MediaInventoryDirectory supplies the configured local storage root to the
// owner-only in-process metadata inventory. Never return it in an HTTP
// response or call a drawing lookup/creation method to inventory a file.
func (service *Service) MediaInventoryDirectory() string {
	if service == nil {
		return ""
	}
	return service.dir
}
