// Package provider implements the Resend Terraform provider.
package provider

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/services/account"
	"github.com/mattoddie/terraform-provider-resend/internal/services/apikey"
	"github.com/mattoddie/terraform-provider-resend/internal/services/automation"
	"github.com/mattoddie/terraform-provider-resend/internal/services/broadcast"
	"github.com/mattoddie/terraform-provider-resend/internal/services/contact"
	"github.com/mattoddie/terraform-provider-resend/internal/services/contactproperty"
	"github.com/mattoddie/terraform-provider-resend/internal/services/domain"
	"github.com/mattoddie/terraform-provider-resend/internal/services/email"
	"github.com/mattoddie/terraform-provider-resend/internal/services/event"
	"github.com/mattoddie/terraform-provider-resend/internal/services/inbox"
	"github.com/mattoddie/terraform-provider-resend/internal/services/segment"
	"github.com/mattoddie/terraform-provider-resend/internal/services/suppression"
	"github.com/mattoddie/terraform-provider-resend/internal/services/template"
	"github.com/mattoddie/terraform-provider-resend/internal/services/topic"
	"github.com/mattoddie/terraform-provider-resend/internal/services/webhook"
)

const (
	defaultBaseURL           = clients.DefaultBaseURL
	defaultRequestsPerSecond = 10
	defaultMaxRetries        = 5
)

var (
	_ provider.Provider                       = (*ResendProvider)(nil)
	_ provider.ProviderWithValidateConfig     = (*ResendProvider)(nil)
	_ provider.ProviderWithActions            = (*ResendProvider)(nil)
	_ provider.ProviderWithListResources      = (*ResendProvider)(nil)
	_ provider.ProviderWithEphemeralResources = (*ResendProvider)(nil)
)

// ResendProvider is the Resend provider implementation.
type ResendProvider struct {
	version string
}

type resendProviderModel struct {
	APIKey            types.String  `tfsdk:"api_key"`
	BaseURL           types.String  `tfsdk:"base_url"`
	RequestsPerSecond types.Float64 `tfsdk:"requests_per_second"`
	MaxRetries        types.Int64   `tfsdk:"max_retries"`
}

// New returns a constructor for the provider, as expected by providerserver.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &ResendProvider{version: version}
	}
}

func (p *ResendProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "resend"
	resp.Version = p.version
}

func (p *ResendProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The Resend provider manages [Resend](https://resend.com) email infrastructure: domains, API keys, contacts, templates, webhooks and related objects.",
		Attributes: map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				MarkdownDescription: "Resend API key (starts with `re_`). Can also be set with the `RESEND_API_KEY` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"base_url": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Resend API. Defaults to `" + defaultBaseURL + "`; a missing trailing `/` is added. Can also be set with the `RESEND_BASE_URL` environment variable.",
				Optional:            true,
			},
			"requests_per_second": schema.Float64Attribute{
				MarkdownDescription: "Maximum API requests per second, shared across all resources. Must be greater than 0. Defaults to `10`. Can also be set with the `RESEND_REQUESTS_PER_SECOND` environment variable.",
				Optional:            true,
				Validators:          []validator.Float64{positiveFloat64{}},
			},
			"max_retries": schema.Int64Attribute{
				MarkdownDescription: "Maximum retries after a rate limit (`429`) or transient server error. `0` disables retries. Defaults to `5`, at most `100`. Can also be set with the `RESEND_MAX_RETRIES` environment variable.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(0, clients.MaxRetriesLimit)},
			},
		},
	}
}

// ValidateConfig warns (not errors) on API keys without the re_ prefix, so
// proxies and mock servers with other key formats still work.
func (p *ResendProvider) ValidateConfig(ctx context.Context, req provider.ValidateConfigRequest, resp *provider.ValidateConfigResponse) {
	var key types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("api_key"), &key)...)
	if resp.Diagnostics.HasError() || key.IsNull() || key.IsUnknown() {
		return
	}
	if !strings.HasPrefix(key.ValueString(), "re_") {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("api_key"),
			"Unexpected Resend API key format",
			"Resend API keys start with \"re_\". Check that the value is a Resend API key.",
		)
	}
}

func (p *ResendProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data resendProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if data.APIKey.IsUnknown() {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_key"),
			"Unknown Resend API key",
			"The provider cannot be configured because api_key is not known until apply. "+
				"Set it to a value that is known at plan time, or use the RESEND_API_KEY environment variable.",
		)
		return
	}
	for name, unknown := range map[string]bool{
		"base_url":            data.BaseURL.IsUnknown(),
		"requests_per_second": data.RequestsPerSecond.IsUnknown(),
		"max_retries":         data.MaxRetries.IsUnknown(),
	} {
		if unknown {
			resp.Diagnostics.AddAttributeError(
				path.Root(name),
				"Unknown provider setting",
				fmt.Sprintf("The provider cannot be configured because %s is not known until apply.", name),
			)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	apiKey := os.Getenv("RESEND_API_KEY")
	if !data.APIKey.IsNull() {
		apiKey = data.APIKey.ValueString()
	}
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("api_key"),
			"Missing Resend API key",
			"Set the api_key provider attribute or the RESEND_API_KEY environment variable.",
		)
		return
	}

	baseURL := os.Getenv("RESEND_BASE_URL")
	if !data.BaseURL.IsNull() {
		baseURL = data.BaseURL.ValueString()
	}
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	u, err := clients.ParseBaseURL(baseURL)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("base_url"), "Invalid base URL", "base_url "+err.Error()+".")
		return
	}
	if clients.IsPlaintextRemote(u) {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("base_url"),
			"Unencrypted base URL",
			fmt.Sprintf("base_url %q uses http for a host other than this machine, so the API key and every "+
				"request are sent unencrypted. Use https unless this is a trusted local proxy or test server.", u.Redacted()),
		)
	}

	rps := float64(defaultRequestsPerSecond)
	switch v := os.Getenv("RESEND_REQUESTS_PER_SECOND"); {
	case !data.RequestsPerSecond.IsNull():
		rps = data.RequestsPerSecond.ValueFloat64()
	case v != "":
		var err error
		rps, err = strconv.ParseFloat(v, 64)
		if err != nil || !(rps > 0) {
			resp.Diagnostics.AddError(
				"Invalid RESEND_REQUESTS_PER_SECOND",
				fmt.Sprintf("RESEND_REQUESTS_PER_SECOND must be a number greater than 0, got %q.", v),
			)
			return
		}
	}
	maxRetries := int64(defaultMaxRetries)
	switch v := os.Getenv("RESEND_MAX_RETRIES"); {
	case !data.MaxRetries.IsNull():
		maxRetries = data.MaxRetries.ValueInt64()
	case v != "":
		var err error
		maxRetries, err = strconv.ParseInt(v, 10, 64)
		if err != nil || maxRetries < 0 || maxRetries > clients.MaxRetriesLimit {
			resp.Diagnostics.AddError(
				"Invalid RESEND_MAX_RETRIES",
				fmt.Sprintf("RESEND_MAX_RETRIES must be a whole number from 0 to %d, got %q.", clients.MaxRetriesLimit, v),
			)
			return
		}
	}

	c, err := clients.New(clients.Config{
		APIKey:            apiKey,
		BaseURL:           baseURL,
		RequestsPerSecond: rps,
		MaxRetries:        maxRetries,
		UserAgent:         userAgent(p.version, req.TerraformVersion),
		Logger: func(ctx context.Context, msg string, fields map[string]any) {
			tflog.Debug(ctx, msg, fields)
		},
	})
	if err != nil {
		resp.Diagnostics.AddError("Configuring the Resend client", err.Error())
		return
	}
	resp.ResourceData = c
	resp.DataSourceData = c
	resp.ListResourceData = c
	resp.ActionData = c
	resp.EphemeralResourceData = c
}

// positiveFloat64 validates that a float64 attribute is greater than 0.
type positiveFloat64 struct{}

func (positiveFloat64) Description(context.Context) string { return "value must be greater than 0" }

func (v positiveFloat64) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (positiveFloat64) ValidateFloat64(_ context.Context, req validator.Float64Request, resp *validator.Float64Response) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if !(req.ConfigValue.ValueFloat64() > 0) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Attribute Value",
			fmt.Sprintf("Attribute %s must be greater than 0, got: %v", req.Path, req.ConfigValue.ValueFloat64()))
	}
}

// userAgent builds the User-Agent header sent with every API request.
func userAgent(providerVersion, terraformVersion string) string {
	return fmt.Sprintf(
		"terraform-provider-resend/%s (+https://registry.terraform.io/providers/mattoddie/resend) terraform/%s",
		providerVersion, terraformVersion,
	)
}

func (p *ResendProvider) Resources(context.Context) []func() resource.Resource {
	return slices.Concat(
		apikey.Resources(),
		domain.Resources(),
		webhook.Resources(),
		template.Resources(),
		topic.Resources(),
		contactproperty.Resources(),
		segment.Resources(),
		contact.Resources(),
		broadcast.Resources(),
		event.Resources(),
		automation.Resources(),
		suppression.Resources(),
		inbox.Resources(),
		email.Resources(),
		account.Resources(),
	)
}

func (p *ResendProvider) DataSources(context.Context) []func() datasource.DataSource {
	return slices.Concat(
		apikey.DataSources(),
		domain.DataSources(),
		webhook.DataSources(),
		template.DataSources(),
		topic.DataSources(),
		contactproperty.DataSources(),
		segment.DataSources(),
		contact.DataSources(),
		broadcast.DataSources(),
		event.DataSources(),
		automation.DataSources(),
		suppression.DataSources(),
		inbox.DataSources(),
		email.DataSources(),
		account.DataSources(),
	)
}

func (p *ResendProvider) ListResources(context.Context) []func() list.ListResource {
	return slices.Concat(
		apikey.ListResources(),
		domain.ListResources(),
		webhook.ListResources(),
		template.ListResources(),
		topic.ListResources(),
		contactproperty.ListResources(),
		segment.ListResources(),
		contact.ListResources(),
		broadcast.ListResources(),
		event.ListResources(),
		automation.ListResources(),
		suppression.ListResources(),
		inbox.ListResources(),
		email.ListResources(),
		account.ListResources(),
	)
}

func (p *ResendProvider) Actions(context.Context) []func() action.Action {
	return slices.Concat(
		apikey.Actions(),
		domain.Actions(),
		webhook.Actions(),
		template.Actions(),
		topic.Actions(),
		contactproperty.Actions(),
		segment.Actions(),
		contact.Actions(),
		broadcast.Actions(),
		event.Actions(),
		automation.Actions(),
		suppression.Actions(),
		inbox.Actions(),
		email.Actions(),
		account.Actions(),
	)
}

func (p *ResendProvider) EphemeralResources(context.Context) []func() ephemeral.EphemeralResource {
	return slices.Concat(
		apikey.EphemeralResources(),
		domain.EphemeralResources(),
		webhook.EphemeralResources(),
		template.EphemeralResources(),
		topic.EphemeralResources(),
		contactproperty.EphemeralResources(),
		segment.EphemeralResources(),
		contact.EphemeralResources(),
		broadcast.EphemeralResources(),
		event.EphemeralResources(),
		automation.EphemeralResources(),
		suppression.EphemeralResources(),
		inbox.EphemeralResources(),
		email.EphemeralResources(),
		account.EphemeralResources(),
	)
}
