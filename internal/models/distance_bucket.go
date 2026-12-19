package models

// BucketDistance turns an exact distance in metres into the range shown to
// clients. The exact number never leaves the server.
func BucketDistance(metres float64) string {
	switch {
	case metres <= 100:
		return "Within 100 m"
	case metres <= 250:
		return "100 to 250 m"
	case metres <= 500:
		return "250 to 500 m"
	case metres <= 1000:
		return "500 m to 1 km"
	default:
		return "Over 1 km"
	}
}
