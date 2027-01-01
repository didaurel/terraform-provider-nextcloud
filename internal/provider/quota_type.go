// quota_type.go - custom string type for Nextcloud user quotas
//
// Confirmed empirically: a quota is WRITTEN as a human-readable string
// ("5 GB", "5GB", "512 MB", "1.5 GB", a plain byte count, or "none") but
// READ BACK as a byte count (quota.quota = 5368709120; -3 for unlimited).
// Storing the response verbatim would make every apply diff forever, so
// this type compares values semantically (in bytes): "5 GB", "5GB" and
// "5368709120" are all equal, and state keeps whatever the user wrote.
//
// Nextcloud also ROUNDS what it stores (see storedQuota), so quotas are
// compared as stored: "1500 MB" reads back as 1.5 GB (1610612736).
package provider

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// quotaUnlimited is Nextcloud's sentinel for "no quota" (confirmed: both
// "none" and "default" read back as -3 on an instance with no default
// quota, which is why "default" is rejected — it can't be told apart).
const quotaUnlimited = -3

// quotaRegex mirrors the units Nextcloud accepts (binary multiples,
// confirmed: "5 GB" = 5*1024^3, "1.5 GB" = 1610612736), case-insensitive,
// optional space between number and unit, optional trailing "b".
var quotaRegex = regexp.MustCompile(`(?i)^\s*(\d+(?:\.\d+)?)\s*([kmgtp]?b?)\s*$`)

var quotaMultipliers = map[string]float64{
	"": 1, "b": 1,
	"k": 1 << 10, "kb": 1 << 10,
	"m": 1 << 20, "mb": 1 << 20,
	"g": 1 << 30, "gb": 1 << 30,
	"t": 1 << 40, "tb": 1 << 40,
	"p": 1 << 50, "pb": 1 << 50,
}

// parseQuota converts a quota string to bytes (quotaUnlimited for "none").
func parseQuota(s string) (int64, error) {
	if strings.EqualFold(strings.TrimSpace(s), "none") {
		return quotaUnlimited, nil
	}
	m := quotaRegex.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("invalid quota %q: expected \"none\" or a size such as \"5 GB\", \"512MB\" or a byte count", s)
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, fmt.Errorf("invalid quota %q: %w", s, err)
	}
	return int64(math.Round(n * quotaMultipliers[strings.ToLower(m[2])])), nil
}

// storedQuota returns the byte count Nextcloud reads back for a quota of b
// bytes. It stores quotas as text produced by OCP\Util::humanFileSize —
// whole KB, then one decimal from MB up — which this reproduces, rounding at
// each unit included (checked against the PHP code over 380,000 values).
// Applying it to an already stored value changes nothing.
func storedQuota(b int64) int64 {
	if b < 1024 { // includes quotaUnlimited
		return b
	}
	value, unit := math.Round(float64(b)/1024), float64(1<<10)
	for value >= 1024 && unit < 1<<50 {
		value = math.Round(value/1024*10) / 10
		unit *= 1024
	}
	return int64(math.Round(value * unit))
}

// sameQuota reports whether Nextcloud stores both quotas as the same value.
// An unparsable quota is never the same as anything.
func sameQuota(a, b string) bool {
	x, errX := parseQuota(a)
	y, errY := parseQuota(b)
	return errX == nil && errY == nil && storedQuota(x) == storedQuota(y)
}

// quotaFromBytes is the canonical string written to state on Read; semantic
// equality then keeps the user's own spelling whenever it's equivalent.
func quotaFromBytes(b int64) string {
	if b == quotaUnlimited {
		return "none"
	}
	return strconv.FormatInt(b, 10)
}

// QuotaType is the attr.Type for quota attributes.
type QuotaType struct {
	basetypes.StringType
}

var _ basetypes.StringTypable = QuotaType{}

func (t QuotaType) Equal(o attr.Type) bool {
	other, ok := o.(QuotaType)
	if !ok {
		return false
	}
	return t.StringType.Equal(other.StringType)
}

func (t QuotaType) String() string {
	return "QuotaType"
}

func (t QuotaType) ValueFromString(ctx context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return QuotaValue{StringValue: in}, nil
}

func (t QuotaType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	attrValue, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	stringValue, ok := attrValue.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type of %T", attrValue)
	}
	stringValuable, diags := t.ValueFromString(ctx, stringValue)
	if diags.HasError() {
		return nil, fmt.Errorf("unexpected error converting StringValue to StringValuable: %v", diags)
	}
	return stringValuable, nil
}

func (t QuotaType) ValueType(ctx context.Context) attr.Value {
	return QuotaValue{}
}

// QuotaValue is a quota string with semantic equality (see sameQuota).
type QuotaValue struct {
	basetypes.StringValue
}

var _ basetypes.StringValuableWithSemanticEquals = QuotaValue{}

func NewQuotaValue(s string) QuotaValue {
	return QuotaValue{StringValue: basetypes.NewStringValue(s)}
}

func (v QuotaValue) Equal(o attr.Value) bool {
	other, ok := o.(QuotaValue)
	if !ok {
		return false
	}
	return v.StringValue.Equal(other.StringValue)
}

func (v QuotaValue) Type(ctx context.Context) attr.Type {
	return QuotaType{}
}

// StringSemanticEquals reports whether two quotas are the same once stored
// by Nextcloud. An unparsable value is never semantically equal to anything
// (the validator rejects it at plan time anyway).
func (v QuotaValue) StringSemanticEquals(ctx context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	newValue, ok := newValuable.(QuotaValue)
	if !ok {
		diags.AddError("Semantic Equality Check Error", fmt.Sprintf("Expected QuotaValue, got %T", newValuable))
		return false, diags
	}

	return sameQuota(v.ValueString(), newValue.ValueString()), diags
}

// quotaKeepEquivalentState plans the prior state value when the configured
// quota is equivalent (e.g. "1 GB" in state, "1GB" in config),
// so a mere respelling never shows up as a change. Explicit rather than
// relying on the framework's semantic-equality hooks, which are documented
// for refresh and post-apply comparisons.
type quotaKeepEquivalentState struct{}

func (m quotaKeepEquivalentState) Description(ctx context.Context) string {
	return "Keeps the prior value when the configured quota is equivalent."
}

func (m quotaKeepEquivalentState) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m quotaKeepEquivalentState) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if sameQuota(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}

// quotaValidator rejects, at plan time, anything parseQuota can't handle —
// including "default", which Nextcloud accepts but reads back exactly like
// "none" on an instance without a default quota.
type quotaValidator struct{}

func (v quotaValidator) Description(ctx context.Context) string {
	return `must be "none" or a size such as "5 GB", "512MB" or a byte count`
}

func (v quotaValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v quotaValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	if strings.EqualFold(strings.TrimSpace(s), "default") {
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported quota",
			`"default" is not supported: Nextcloud reads it back exactly like "none" when no default quota is configured, so it can't be tracked reliably. Set an explicit size, or "none".`)
		return
	}
	if _, err := parseQuota(s); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid quota", err.Error())
	}
}
