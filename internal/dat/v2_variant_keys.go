package dat

// V2VariantKeys allocates readable keys for a batch of new outputs in one
// game. Explicitly reviewed keys retain their spelling. Existing owners are
// checked separately when the prepared card is validated.
func V2VariantKeys(inputs []V2VariantInput) ([]string, error) {
	rows := make([]reviewedVariant, len(inputs))
	for i, in := range inputs {
		row, err := prepareV2Variant(in)
		if err != nil {
			return nil, err
		}
		rows[i] = row
	}
	if err := disambiguateV2Variants(rows); err != nil {
		return nil, err
	}
	keys := make([]string, len(rows))
	for i, row := range rows {
		keys[i] = row.key
	}
	return keys, nil
}
