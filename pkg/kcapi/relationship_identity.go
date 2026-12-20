package kcapi

// ItemUsesNaturalKey reports whether the registry binds the item placeholder
// to a representation field other than the server-assigned ID.
func (k RelationshipKind) ItemUsesNaturalKey() bool {
	return k.ItemParamName != "" && k.ItemParamName != "id"
}
