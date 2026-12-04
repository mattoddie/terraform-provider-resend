package tfx

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// RevalidateAction reruns an action's validation on the configuration Invoke
// receives. Terraform validates action config only once, while values may
// still be unknown (and validators skip those), so Invoke calls this first to
// reject bad config before it reaches the API.
//
// It checks what the framework does: required attributes, every attribute's
// and block's validators (nested included), ConfigValidators and
// ValidateConfig.
func RevalidateAction(ctx context.Context, a action.Action, config tfsdk.Config) diag.Diagnostics {
	var diags diag.Diagnostics
	s, ok := config.Schema.(schema.Schema)
	if !ok {
		diags.AddError("Validating the action configuration",
			fmt.Sprintf("Unexpected schema type %T. This is a bug in the provider; please report it.", config.Schema))
		return diags
	}
	for _, name := range slices.Sorted(maps.Keys(s.Attributes)) {
		p := path.Root(name)
		var v attr.Value
		if d := config.GetAttribute(ctx, p, &v); d.HasError() {
			diags.Append(d...)
			return diags
		}
		validateAttribute(ctx, config, s.Attributes[name], p, v, &diags)
	}
	for _, name := range slices.Sorted(maps.Keys(s.Blocks)) {
		validateBlock(ctx, config, s.Blocks[name], path.Root(name), &diags)
	}
	req := action.ValidateConfigRequest{Config: config}
	if withValidators, ok := a.(action.ActionWithConfigValidators); ok {
		for _, v := range withValidators.ConfigValidators(ctx) {
			resp := &action.ValidateConfigResponse{}
			v.ValidateAction(ctx, req, resp)
			diags.Append(resp.Diagnostics...)
		}
	}
	if withValidate, ok := a.(action.ActionWithValidateConfig); ok {
		resp := &action.ValidateConfigResponse{}
		withValidate.ValidateConfig(ctx, req, resp)
		diags.Append(resp.Diagnostics...)
	}
	return diags
}

// validateAttribute checks one attribute's value: required, its validators,
// then its nested attributes.
func validateAttribute(ctx context.Context, config tfsdk.Config, a schema.Attribute, p path.Path, v attr.Value, diags *diag.Diagnostics) {
	isNull := v.IsNull()
	if dyn, ok := v.(basetypes.DynamicValuable); ok && !isNull && !v.IsUnknown() {
		if dv, d := dyn.ToDynamicValue(ctx); !d.HasError() {
			isNull = dv.IsUnderlyingValueNull()
		}
	}
	if a.IsRequired() && isNull {
		diags.AddAttributeError(p, "Missing Configuration for Required Attribute",
			fmt.Sprintf("Must set a configuration value for the %s attribute as the provider has marked it as required.", p))
	}
	runValidators(ctx, config, a, p, v, diags)
	validateNested(ctx, config, a, p, v, diags)
}

// runValidators runs the validators of an attribute or block of any type.
func runValidators(ctx context.Context, config tfsdk.Config, a any, p path.Path, v attr.Value, diags *diag.Diagnostics) {
	expr := p.Expression()
	switch t := a.(type) {
	case interface{ StringValidators() []validator.String }:
		if val, ok := v.(basetypes.StringValuable); ok {
			cv, d := val.ToStringValue(ctx)
			diags.Append(d...)
			req := validator.StringRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.StringValidators() {
				resp := &validator.StringResponse{}
				x.ValidateString(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ BoolValidators() []validator.Bool }:
		if val, ok := v.(basetypes.BoolValuable); ok {
			cv, d := val.ToBoolValue(ctx)
			diags.Append(d...)
			req := validator.BoolRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.BoolValidators() {
				resp := &validator.BoolResponse{}
				x.ValidateBool(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ Int64Validators() []validator.Int64 }:
		if val, ok := v.(basetypes.Int64Valuable); ok {
			cv, d := val.ToInt64Value(ctx)
			diags.Append(d...)
			req := validator.Int64Request{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.Int64Validators() {
				resp := &validator.Int64Response{}
				x.ValidateInt64(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ Int32Validators() []validator.Int32 }:
		if val, ok := v.(basetypes.Int32Valuable); ok {
			cv, d := val.ToInt32Value(ctx)
			diags.Append(d...)
			req := validator.Int32Request{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.Int32Validators() {
				resp := &validator.Int32Response{}
				x.ValidateInt32(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ Float64Validators() []validator.Float64 }:
		if val, ok := v.(basetypes.Float64Valuable); ok {
			cv, d := val.ToFloat64Value(ctx)
			diags.Append(d...)
			req := validator.Float64Request{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.Float64Validators() {
				resp := &validator.Float64Response{}
				x.ValidateFloat64(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ Float32Validators() []validator.Float32 }:
		if val, ok := v.(basetypes.Float32Valuable); ok {
			cv, d := val.ToFloat32Value(ctx)
			diags.Append(d...)
			req := validator.Float32Request{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.Float32Validators() {
				resp := &validator.Float32Response{}
				x.ValidateFloat32(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ NumberValidators() []validator.Number }:
		if val, ok := v.(basetypes.NumberValuable); ok {
			cv, d := val.ToNumberValue(ctx)
			diags.Append(d...)
			req := validator.NumberRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.NumberValidators() {
				resp := &validator.NumberResponse{}
				x.ValidateNumber(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ ListValidators() []validator.List }:
		if val, ok := v.(basetypes.ListValuable); ok {
			cv, d := val.ToListValue(ctx)
			diags.Append(d...)
			req := validator.ListRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.ListValidators() {
				resp := &validator.ListResponse{}
				x.ValidateList(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ SetValidators() []validator.Set }:
		if val, ok := v.(basetypes.SetValuable); ok {
			cv, d := val.ToSetValue(ctx)
			diags.Append(d...)
			req := validator.SetRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.SetValidators() {
				resp := &validator.SetResponse{}
				x.ValidateSet(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ MapValidators() []validator.Map }:
		if val, ok := v.(basetypes.MapValuable); ok {
			cv, d := val.ToMapValue(ctx)
			diags.Append(d...)
			req := validator.MapRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.MapValidators() {
				resp := &validator.MapResponse{}
				x.ValidateMap(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	case interface{ ObjectValidators() []validator.Object }:
		if val, ok := v.(basetypes.ObjectValuable); ok {
			runObjectValidators(ctx, config, t.ObjectValidators(), p, val, diags)
		}
	case interface{ DynamicValidators() []validator.Dynamic }:
		if val, ok := v.(basetypes.DynamicValuable); ok {
			cv, d := val.ToDynamicValue(ctx)
			diags.Append(d...)
			req := validator.DynamicRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: expr}
			for _, x := range t.DynamicValidators() {
				resp := &validator.DynamicResponse{}
				x.ValidateDynamic(ctx, req, resp)
				diags.Append(resp.Diagnostics...)
			}
		}
	}
}

func runObjectValidators(ctx context.Context, config tfsdk.Config, validators []validator.Object, p path.Path, v basetypes.ObjectValuable, diags *diag.Diagnostics) {
	cv, d := v.ToObjectValue(ctx)
	diags.Append(d...)
	req := validator.ObjectRequest{Config: config, ConfigValue: cv, Path: p, PathExpression: p.Expression()}
	for _, x := range validators {
		resp := &validator.ObjectResponse{}
		x.ValidateObject(ctx, req, resp)
		diags.Append(resp.Diagnostics...)
	}
}

// validateNested walks the nested attributes of a nested attribute's value.
func validateNested(ctx context.Context, config tfsdk.Config, a schema.Attribute, p path.Path, v attr.Value, diags *diag.Diagnostics) {
	switch t := a.(type) {
	case schema.ListNestedAttribute:
		if val, ok := v.(basetypes.ListValuable); ok {
			l, d := val.ToListValue(ctx)
			diags.Append(d...)
			for i, el := range l.Elements() {
				validateNestedObject(ctx, config, t.NestedObject, p.AtListIndex(i), el, diags)
			}
		}
	case schema.SetNestedAttribute:
		if val, ok := v.(basetypes.SetValuable); ok {
			s, d := val.ToSetValue(ctx)
			diags.Append(d...)
			for _, el := range s.Elements() {
				validateNestedObject(ctx, config, t.NestedObject, p.AtSetValue(el), el, diags)
			}
		}
	case schema.MapNestedAttribute:
		if val, ok := v.(basetypes.MapValuable); ok {
			m, d := val.ToMapValue(ctx)
			diags.Append(d...)
			for _, k := range slices.Sorted(maps.Keys(m.Elements())) {
				validateNestedObject(ctx, config, t.NestedObject, p.AtMapKey(k), m.Elements()[k], diags)
			}
		}
	case schema.SingleNestedAttribute:
		validateNestedObject(ctx, config, schema.NestedAttributeObject{Attributes: t.Attributes}, p, v, diags)
	}
}

// validateNestedObject checks one object of a nested attribute: its
// validators, then its attributes. Null or unknown objects are skipped inside.
func validateNestedObject(ctx context.Context, config tfsdk.Config, o schema.NestedAttributeObject, p path.Path, v attr.Value, diags *diag.Diagnostics) {
	val, ok := v.(basetypes.ObjectValuable)
	if !ok || v.IsNull() || v.IsUnknown() {
		return
	}
	runObjectValidators(ctx, config, o.Validators, p, val, diags)
	obj, d := val.ToObjectValue(ctx)
	diags.Append(d...)
	attrs := obj.Attributes()
	for _, name := range slices.Sorted(maps.Keys(o.Attributes)) {
		if av, ok := attrs[name]; ok {
			validateAttribute(ctx, config, o.Attributes[name], p.AtName(name), av, diags)
		}
	}
}

// validateBlock checks a block's validators, then each of its objects. Like
// the framework, it checks a single nested block's object even when null.
func validateBlock(ctx context.Context, config tfsdk.Config, b schema.Block, p path.Path, diags *diag.Diagnostics) {
	var v attr.Value
	if d := config.GetAttribute(ctx, p, &v); d.HasError() {
		diags.Append(d...)
		return
	}
	runValidators(ctx, config, b, p, v, diags)
	switch t := b.(type) {
	case schema.ListNestedBlock:
		if val, ok := v.(basetypes.ListValuable); ok {
			l, d := val.ToListValue(ctx)
			diags.Append(d...)
			for i := range l.Elements() {
				validateBlockObject(ctx, config, t.NestedObject, p.AtListIndex(i), diags)
			}
		}
	case schema.SetNestedBlock:
		if val, ok := v.(basetypes.SetValuable); ok {
			s, d := val.ToSetValue(ctx)
			diags.Append(d...)
			for _, el := range s.Elements() {
				validateBlockObject(ctx, config, t.NestedObject, p.AtSetValue(el), diags)
			}
		}
	case schema.SingleNestedBlock:
		// The block's own ObjectValidators ran above.
		validateBlockObject(ctx, config, schema.NestedBlockObject{Attributes: t.Attributes, Blocks: t.Blocks}, p, diags)
	default:
		diags.AddAttributeError(p, "Validating the action configuration",
			fmt.Sprintf("Unexpected block type %T. This is a bug in the provider; please report it.", b))
	}
}

// validateBlockObject checks one block object: its validators, then its
// attributes and blocks, read from the configuration at their paths.
func validateBlockObject(ctx context.Context, config tfsdk.Config, o schema.NestedBlockObject, p path.Path, diags *diag.Diagnostics) {
	if len(o.Validators) > 0 {
		var v attr.Value
		if d := config.GetAttribute(ctx, p, &v); d.HasError() {
			diags.Append(d...)
			return
		}
		if val, ok := v.(basetypes.ObjectValuable); ok {
			runObjectValidators(ctx, config, o.Validators, p, val, diags)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(o.Attributes)) {
		ap := p.AtName(name)
		var v attr.Value
		if d := config.GetAttribute(ctx, ap, &v); d.HasError() {
			diags.Append(d...)
			continue
		}
		validateAttribute(ctx, config, o.Attributes[name], ap, v, diags)
	}
	for _, name := range slices.Sorted(maps.Keys(o.Blocks)) {
		validateBlock(ctx, config, o.Blocks[name], p.AtName(name), diags)
	}
}
