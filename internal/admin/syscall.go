package admin

// familyProviderValid guards the family filter provider keys.
func familyProviderValid(key string) bool {
	switch key {
	case "cleanbrowsing", "cloudflare", "adguard", "opendns":
		return true
	}
	return false
}
