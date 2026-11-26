package transactionimport

import "strings"

// ApplyResolutions applies only versioned, explicit target decisions to the
// normalized copy. The immutable source snapshot is never rewritten.
func ApplyResolutions(orders []NormalizedOrder, resolutions []ImportResolution) ([]NormalizedOrder, error) {
	byTarget := make(map[string]ImportResolution, len(resolutions))
	orderedKeys := make([]string, 0, len(resolutions))
	for _, resolution := range resolutions {
		if resolution.OccurrenceID == "" || resolution.CanonicalEntityID == "" {
			return nil, ErrBatchConflict
		}
		if resolution.Field != "buyer" && resolution.Field != "crm_customer" && resolution.Field != "product" && resolution.Field != "variation" && resolution.Field != "sales" && resolution.Field != "korsal" && resolution.Field != "voucher" && resolution.Field != "region" {
			return nil, ErrBatchConflict
		}
		domain := resolution.Field
		if domain == "buyer" || domain == "crm_customer" {
			domain = "buyer"
		}
		if domain == "product" || domain == "variation" {
			domain = "item"
		}
		key := resolution.OccurrenceID + "\x00" + domain + "\x00" + resolution.TargetRef + "\x00" + resolution.TargetField
		if _, exists := byTarget[key]; !exists {
			orderedKeys = append(orderedKeys, key)
		}
		byTarget[key] = resolution // newer explicit correction replaces the older event
	}
	out := make([]NormalizedOrder, len(orders))
	for i, order := range orders {
		fields := cloneFieldValues(order.Fields)
		details := make([]map[string]FieldValue, len(order.Details))
		for j, line := range order.Details {
			details[j] = cloneFieldValues(line)
		}
		occurrence := strings.TrimSpace(fields["source_transaction_ref"].Normalized)
		if occurrence == "" {
			occurrence = strings.TrimSpace(fields["source_invoice_ref"].Normalized)
		}
		for _, key := range orderedKeys {
			resolution := byTarget[key]
			if !strings.HasPrefix(key, occurrence+"\x00") {
				continue
			}
			switch resolution.Field {
			case "buyer", "crm_customer":
				buyerType := "consumer"
				if resolution.Field == "crm_customer" {
					buyerType = "crm"
				}
				fields["buyer_type"] = FieldValue{Raw: resolution.CanonicalEntityID, Display: resolution.CanonicalEntityID, Normalized: buyerType}
				fields["buyer_reference"] = FieldValue{Raw: resolution.CanonicalEntityID, Display: resolution.CanonicalEntityID, Normalized: resolution.CanonicalEntityID}
			case "voucher":
				fields["voucher_code"] = FieldValue{Raw: resolution.CanonicalEntityID, Display: resolution.CanonicalEntityID, Normalized: resolution.CanonicalEntityID}
			case "sales":
				fields["expected_sales_ref"] = FieldValue{Raw: resolution.CanonicalEntityID, Display: resolution.CanonicalEntityID, Normalized: resolution.CanonicalEntityID}
			case "korsal":
				fields["expected_korsal_ref"] = FieldValue{Raw: resolution.CanonicalEntityID, Display: resolution.CanonicalEntityID, Normalized: resolution.CanonicalEntityID}
			case "region":
				if resolution.TargetField != "province_id" && resolution.TargetField != "regency_id" && resolution.TargetField != "district_id" && resolution.TargetField != "village_id" && resolution.TargetField != "address_id" {
					return nil, ErrBatchConflict
				}
				fields[resolution.TargetField] = FieldValue{Raw: resolution.CanonicalEntityID, Display: resolution.CanonicalEntityID, Normalized: resolution.CanonicalEntityID}
			case "product", "variation":
				if resolution.TargetRef == "" {
					return nil, ErrBatchConflict
				}
				matched := -1
				for j, detail := range details {
					if strings.TrimSpace(detail["source_item_ref"].Normalized) != resolution.TargetRef {
						continue
					}
					if matched >= 0 {
						return nil, ErrBatchConflict
					}
					matched = j
				}
				if matched < 0 {
					return nil, ErrEntityNotFound
				}
				details[matched]["sku"] = FieldValue{Raw: resolution.CanonicalEntityID, Display: resolution.CanonicalEntityID, Normalized: resolution.CanonicalEntityID}
			}
			delete(byTarget, key)
		}
		out[i] = NormalizedOrder{Fields: fields, Details: details, Payments: order.Payments}
	}
	if len(byTarget) != 0 {
		return nil, ErrEntityNotFound
	}
	return out, nil
}

func cloneFieldValues(input map[string]FieldValue) map[string]FieldValue {
	clone := make(map[string]FieldValue, len(input))
	for key, value := range input {
		clone[key] = value
	}
	return clone
}

// ApplyBuyerResolutions remains for call sites/tests from the first contract revision.
func ApplyBuyerResolutions(orders []NormalizedOrder, resolutions []ImportResolution) ([]NormalizedOrder, error) {
	for _, resolution := range resolutions {
		if resolution.Field != "buyer" && resolution.Field != "crm_customer" {
			return nil, ErrBatchConflict
		}
	}
	return ApplyResolutions(orders, resolutions)
}
