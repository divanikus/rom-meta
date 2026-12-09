package dat

// ProposeDiscSlots lets read-only review use the same numbering and total
// checks as import. A non-empty reason means no sequence was established.
func ProposeDiscSlots(members []DiscSetMember) ([]DiscSetMember, string) {
	return proposedDiscSlots(members)
}

// ProtectedDiscQualifier identifies release boundaries that subtitle
// inference must preserve, including regions, languages and revisions.
func ProtectedDiscQualifier(tag string) bool {
	return protectedQualifier(tag)
}
