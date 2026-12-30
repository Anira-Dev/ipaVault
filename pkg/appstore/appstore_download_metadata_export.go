package appstore

// EnrichPurchaseMetadata fills missing App Store purchaser and accountInfo
// fields in an IPA's iTunesMetadata.plist dictionary using upstream's
// metadataWithAccount logic without overwriting store-supplied values.
func EnrichPurchaseMetadata(metadata map[string]any, acc Account) map[string]any {
	return metadataWithAccount(copyMetadata(metadata), acc)
}
