package cash

func YuanToCents(yuan float64) uint64 {
	return uint64(yuan * 100)
}

func CentsToYuan(cents uint64) float64 {
	return float64(cents) / 100
}
