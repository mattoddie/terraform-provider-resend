package domain

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"
)

// Record keys. The keys of resend_domain.records are known at plan time, so
// for_each over them works in the same apply that creates the domain.
const (
	keySPFMX       = "spf_mx"
	keySPFTXT      = "spf_txt"
	keyDKIM        = "dkim"
	keyReceivingMX = "receiving_mx"
	keyTracking    = "tracking"
	keyTrackingCAA = "tracking_caa"
)

// legacyDKIMKey matches the numbered keys of domains that have more than one
// DKIM record (older domains have three DKIM CNAMEs).
var legacyDKIMKey = regexp.MustCompile(`^dkim_[0-9]+$`)

// RecordKeys returns the keys resend_domain plans for records, in a stable
// order: spf_mx, spf_txt and dkim when sending is enabled, receiving_mx when
// receiving is enabled, and tracking when trackingSubdomain is set.
func RecordKeys(sendingEnabled, receivingEnabled bool, trackingSubdomain string) []string {
	keys := []string{}
	if sendingEnabled {
		keys = append(keys, keySPFMX, keySPFTXT, keyDKIM)
	}
	if receivingEnabled {
		keys = append(keys, keyReceivingMX)
	}
	if trackingSubdomain != "" {
		keys = append(keys, keyTracking)
	}
	return keys
}

// KeyRecords keys the records of a domain by purpose:
//
//   - record SPF: spf_mx and spf_txt (spf_<type> for any other DNS type);
//   - record DKIM: dkim, or dkim_1..n sorted by name when there are several;
//   - record Receiving: receiving_mx;
//   - record Tracking: tracking; record TrackingCAA: tracking_caa;
//   - any other record kind: <lower-cased kind>_1..n sorted by name, so
//     record kinds Resend adds later still show up.
//
// When two records would share a key, both are numbered the same way as
// DKIM, so no record is ever dropped.
func KeyRecords(records []resend.Record) map[string]resend.Record {
	groups := map[string][]resend.Record{}
	numbered := map[string]bool{}
	for _, r := range records {
		base, alwaysNumbered := recordBaseKey(r)
		groups[base] = append(groups[base], r)
		numbered[base] = numbered[base] || alwaysNumbered
	}
	out := make(map[string]resend.Record, len(records))
	for base, rs := range groups {
		if len(rs) == 1 && !numbered[base] {
			out[base] = rs[0]
			continue
		}
		slices.SortStableFunc(rs, func(a, b resend.Record) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Type, b.Type), cmp.Compare(a.Value, b.Value))
		})
		for i, r := range rs {
			out[fmt.Sprintf("%s_%d", base, i+1)] = r
		}
	}
	return out
}

func recordBaseKey(r resend.Record) (base string, alwaysNumbered bool) {
	switch r.Record {
	case resend.RecordTypeSPF:
		return "spf_" + strings.ToLower(r.Type), false
	case resend.RecordTypeDKIM:
		return keyDKIM, false
	case "Receiving":
		return "receiving_" + strings.ToLower(r.Type), false
	case resend.RecordTypeTracking:
		return keyTracking, false
	case resend.RecordTypeTrackingCAA:
		return keyTrackingCAA, false
	}
	return strings.ToLower(r.Record), true
}

// plannedKeys is RecordKeys adjusted for a domain that already exists: when
// its records hold numbered DKIM keys (legacy three-CNAME DKIM, which only
// imported domains have), those keys take the place of dkim.
func plannedKeys(sendingEnabled, receivingEnabled bool, trackingSubdomain string, existing []string) []string {
	keys := RecordKeys(sendingEnabled, receivingEnabled, trackingSubdomain)
	var legacy []string
	for _, k := range existing {
		if legacyDKIMKey.MatchString(k) {
			legacy = append(legacy, k)
		}
	}
	i := slices.Index(keys, keyDKIM)
	if i < 0 || len(legacy) == 0 || slices.Contains(existing, keyDKIM) {
		return keys
	}
	// dkim_2 before dkim_10: shorter keys first, then by text.
	slices.SortFunc(legacy, func(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) })
	return slices.Concat(keys[:i], legacy, keys[i+1:])
}

// splitRecords divides keyed records into those whose key is planned, which
// belong in records, and the rest, which belong in extra_records. missing
// lists planned keys the API did not return.
func splitRecords(keyed map[string]resend.Record, planned []string) (records, extra map[string]resend.Record, missing []string) {
	records = map[string]resend.Record{}
	extra = map[string]resend.Record{}
	for k, r := range keyed {
		if slices.Contains(planned, k) {
			records[k] = r
		} else {
			extra[k] = r
		}
	}
	for _, k := range planned {
		if _, ok := keyed[k]; !ok {
			missing = append(missing, k)
		}
	}
	return records, extra, missing
}

// recordAttrTypes is the object type of one record in records and
// extra_records.
var recordAttrTypes = map[string]attr.Type{
	"name":     types.StringType,
	"type":     types.StringType,
	"value":    types.StringType,
	"ttl":      types.StringType,
	"priority": types.Int64Type,
	"status":   types.StringType,
}

var recordObjectType = types.ObjectType{AttrTypes: recordAttrTypes}

// recordAttrDescriptions documents the record attributes, for the resource
// and data source schemas alike.
var recordAttrDescriptions = map[string]string{
	"name":     "The host name of the record, as Resend returns it (for example `send` or `resend._domainkey`).",
	"type":     "The DNS record type: `MX`, `TXT`, `CNAME` or `CAA`.",
	"value":    "The value of the record.",
	"ttl":      "The time to live Resend suggests, for example `Auto`.",
	"priority": "The priority of an `MX` record; null for other types.",
	"status": "The verification status of the record: `not_started`, `pending`, `verified`, " +
		"`failed` or `temporary_failure`.",
}

// recordsValue converts keyed records to a map value of record objects.
func recordsValue(records map[string]resend.Record) (types.Map, diag.Diagnostics) {
	var diags diag.Diagnostics
	elems := make(map[string]attr.Value, len(records))
	for k, r := range records {
		priority := types.Int64Null()
		if r.Priority != "" {
			n, err := r.Priority.Int64()
			if err != nil {
				diags.AddError("Unexpected DNS record priority",
					fmt.Sprintf("Resend returned priority %q for the %s record, which is not a whole number.", r.Priority, k))
				continue
			}
			priority = types.Int64Value(n)
		}
		obj, d := types.ObjectValue(recordAttrTypes, map[string]attr.Value{
			"name":     types.StringValue(r.Name),
			"type":     types.StringValue(r.Type),
			"value":    types.StringValue(r.Value),
			"ttl":      types.StringValue(r.Ttl),
			"priority": priority,
			"status":   types.StringValue(r.Status),
		})
		diags.Append(d...)
		elems[k] = obj
	}
	m, d := types.MapValue(recordObjectType, elems)
	diags.Append(d...)
	return m, diags
}

// plannedRecordsValue is the plan-time value of records: the planned keys,
// each with an unknown record.
func plannedRecordsValue(keys []string) types.Map {
	elems := make(map[string]attr.Value, len(keys))
	for _, k := range keys {
		elems[k] = types.ObjectUnknown(recordAttrTypes)
	}
	return types.MapValueMust(recordObjectType, elems)
}
