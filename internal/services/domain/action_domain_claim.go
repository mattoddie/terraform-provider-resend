package domain

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// claimEndStatuses are the claim statuses that mean the claim did not, and
// will not, go through.
var claimEndStatuses = []string{
	resend.DomainClaimStatusBlocked, resend.DomainClaimStatusExpired, resend.DomainClaimStatusSuperseded,
	resend.DomainClaimStatusCanceled, resend.DomainClaimStatusFailed,
}

var (
	_ action.Action              = (*domainClaimAction)(nil)
	_ action.ActionWithConfigure = (*domainClaimAction)(nil)
)

// NewDomainClaimAction returns the resend_domain_claim action.
func NewDomainClaimAction() action.Action { return &domainClaimAction{} }

type domainClaimAction struct {
	client *clients.Clients
}

type domainClaimModel struct {
	Name              types.String `tfsdk:"name"`
	Region            types.String `tfsdk:"region"`
	CustomReturnPath  types.String `tfsdk:"custom_return_path"`
	TrackingSubdomain types.String `tfsdk:"tracking_subdomain"`
	OpenTracking      types.Bool   `tfsdk:"open_tracking"`
	ClickTracking     types.Bool   `tfsdk:"click_tracking"`
}

func (a *domainClaimAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_claim"
}

func (a *domainClaimAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Claims a domain that another Resend team has verified, moving it to this team. " +
			"Resend creates a placeholder domain and a claim with a `TXT` record proving ownership, then the " +
			"action asks Resend to verify the claim; both steps report the claim's status and the `TXT` " +
			"record as progress. Verification runs in the background while the claim is `pending`, until it " +
			"expires (the progress shows when), so publish the `TXT` record promptly. Follow the claim with " +
			"the `resend_domain_claim` data source or in the Resend dashboard. Invoking the action again starts a new claim, which may supersede this " +
			"one with a new `TXT` record.",
		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				MarkdownDescription: "The domain to claim, for example `example.com`. Sent in lower case, as Resend " +
					"stores it.",
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"region": schema.StringAttribute{
				MarkdownDescription: "The region the claimed domain sends from: `us-east-1`, `eu-west-1`, " +
					"`sa-east-1` or `ap-northeast-1`. The API default is `us-east-1`.",
				Optional:   true,
				Validators: regionValidators(),
			},
			"custom_return_path": schema.StringAttribute{
				MarkdownDescription: "The subdomain used for the Return-Path address. The API default is `send`. " +
					"Sent in lower case, as Resend stores it.",
				Optional:   true,
				Validators: returnPathValidators(),
			},
			"tracking_subdomain": schema.StringAttribute{
				MarkdownDescription: "The subdomain that serves open and click tracking links, for example `links`. " +
					"Unset by default. Sent in lower case, as Resend stores it.",
				Optional:   true,
				Validators: trackingSubdomainValidators(),
			},
			"open_tracking": schema.BoolAttribute{
				MarkdownDescription: "Whether to track opens of emails sent from the domain. The API default is `false`.",
				Optional:            true,
			},
			"click_tracking": schema.BoolAttribute{
				MarkdownDescription: "Whether to track clicks in emails sent from the domain. The API default is `false`.",
				Optional:            true,
			},
		},
	}
}

func (a *domainClaimAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *domainClaimAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config domainClaimModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	claim, err := a.client.SDK.DomainClaims.CreateWithContext(ctx, &resend.CreateDomainClaimRequest{
		Name:              strings.ToLower(config.Name.ValueString()),
		Region:            config.Region.ValueString(),
		CustomReturnPath:  strings.ToLower(config.CustomReturnPath.ValueString()),
		TrackingSubdomain: strings.ToLower(config.TrackingSubdomain.ValueString()),
		OpenTracking:      tfx.KnownBoolPointer(config.OpenTracking),
		ClickTracking:     tfx.KnownBoolPointer(config.ClickTracking),
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Claiming domain", err)
		return
	}
	msg := fmt.Sprintf("Claim for %s created (status %s)", claim.Name, claim.Status)
	if rec := claim.Record; rec != nil {
		msg += fmt.Sprintf("; publish the ownership record: %s %s %s", rec.Name, rec.Type, rec.Value)
	}
	if claim.ExpiresAt != "" {
		msg += "; the claim expires at " + claim.ExpiresAt
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
	if claimEnded(&resp.Diagnostics, claim) {
		return
	}

	verified, err := a.client.SDK.DomainClaims.VerifyWithContext(ctx, url.PathEscape(claim.DomainId))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Requesting claim verification", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{
		Message: fmt.Sprintf("Claim verification requested for %s (status %s)", claim.Name, verified.Status),
	})
	claimEnded(&resp.Diagnostics, verified)
}

// claimEnded adds an error and returns true when the claim has a status that
// means it will not go through.
func claimEnded(diags *diag.Diagnostics, claim resend.DomainClaim) bool {
	if !slices.Contains(claimEndStatuses, claim.Status) {
		return false
	}
	detail := fmt.Sprintf("The claim for %s is %s.", claim.Name, claim.Status)
	if claim.BlockedReason != "" {
		detail += " Blocked reason: " + claim.BlockedReason + "."
	}
	if claim.FailureReason != "" {
		detail += " Failure reason: " + claim.FailureReason + "."
	}
	diags.AddError("Domain claim "+claim.Status, detail)
	return true
}
