package domain

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// pollInterval is how often resend_domain_verification reads the domain while
// it waits. Tests shorten it (see export_test.go).
var pollInterval = 10 * time.Second

// reverifyInterval is how often resend_domain_verification asks Resend to
// verify the domain again while it waits. Tests shorten it.
var reverifyInterval = 60 * time.Second

// defaultVerificationTimeout is the default create timeout of
// resend_domain_verification.
const defaultVerificationTimeout = 30 * time.Minute

// The values of wait_for: the records a capability needs.
const (
	waitSending   = "sending"
	waitReceiving = "receiving"
	waitTracking  = "tracking"
)

var waitForOptions = []string{waitSending, waitReceiving, waitTracking}

// scopeOptions are the values of scope: the records a verify request can be
// limited to.
var scopeOptions = []string{resend.VerifyDomainScopeForge}

// scopeDescription documents scope, for resend_domain_verify and (with more
// on waiting and replacement) resend_domain_verification.
const scopeDescription = "Limits the check to some of the domain's records. The only value is `forge`: " +
	"Resend then checks only the Forge records (the Forge return-path `CNAME`, `spf_cname`, and a " +
	"receiving domain's `receiving_mx`), and the other records keep their status, so sending is never " +
	"interrupted. Resend recommends it whenever you verify a Forge record. Forge must be enabled on the " +
	"domain (with `resend_domain_forge`), or Resend answers `forge_not_enabled`. When omitted, every " +
	"record is checked."

func scopeValidators() []validator.Set {
	return []validator.Set{
		setvalidator.SizeAtLeast(1),
		setvalidator.ValueStringsAre(stringvalidator.OneOf(scopeOptions...)),
	}
}

// verifyOptions converts scope to the SDK's verify options; a null scope
// checks every record.
func verifyOptions(ctx context.Context, scope types.Set) (*resend.VerifyDomainOptions, diag.Diagnostics) {
	opts := &resend.VerifyDomainOptions{}
	if scope.IsNull() || scope.IsUnknown() {
		return opts, nil
	}
	var values []string
	diags := scope.ElementsAs(ctx, &values, false)
	slices.Sort(values)
	opts.Scope = values
	return opts, diags
}

// isForgeRecord reports whether a verify request with the forge scope checks
// the record: the Forge return-path CNAME, and the receiving MX, which
// enabling Forge moves (the API does not say whether it has moved).
func isForgeRecord(r resend.Record) bool {
	return (r.Record == resend.RecordTypeSPF && r.Type == "CNAME") || r.Record == "Receiving"
}

var (
	_ resource.Resource              = (*domainVerificationResource)(nil)
	_ resource.ResourceWithConfigure = (*domainVerificationResource)(nil)
)

// NewDomainVerificationResource returns the resend_domain_verification
// resource.
func NewDomainVerificationResource() resource.Resource { return &domainVerificationResource{} }

type domainVerificationResource struct {
	client *clients.Clients
}

type domainVerificationModel struct {
	ID         types.String   `tfsdk:"id"`
	DomainID   types.String   `tfsdk:"domain_id"`
	WaitFor    types.Set      `tfsdk:"wait_for"`
	Scope      types.Set      `tfsdk:"scope"`
	Status     types.String   `tfsdk:"status"`
	VerifiedAt types.String   `tfsdk:"verified_at"`
	Timeouts   timeouts.Value `tfsdk:"timeouts"`
}

func (r *domainVerificationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_verification"
}

func (r *domainVerificationResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	to := timeouts.Attributes(ctx, timeouts.Opts{Create: true}).(schema.SingleNestedAttribute)
	to.MarkdownDescription = "How long to wait for verification."
	create := to.Attributes["create"].(schema.StringAttribute)
	create.MarkdownDescription = "How long to wait for Resend to verify the domain, as a " +
		"[duration](https://pkg.go.dev/time#ParseDuration) such as `30m` or `1h`. The default is `30m`. Changing " +
		"it is an in-place change that does not verify again."
	to.Attributes["create"] = create

	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Asks Resend to verify a domain's DNS records and waits until it has: it reads " +
			"the domain every 10 seconds until `status` is `verified` and every record `wait_for` covers is " +
			"verified, or until the `create` timeout. Resend may check records only when asked, so it " +
			"requests verification again every minute; a `failed` status before the timeout does not stop " +
			"it. On timeout the apply fails, listing the unverified records, and nothing is saved to state: " +
			"fix the DNS records and apply again. Destroying it only removes it from state; the domain stays " +
			"verified.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain; the same as `domain_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"domain_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain to verify, usually `resend_domain.<name>.id`. Changing it " +
					"forces a new verification.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"wait_for": schema.SetAttribute{
				MarkdownDescription: "Which records must be verified, besides the domain itself: `sending` " +
					"(the `spf_*` and `dkim*` records, including any Forge return-path record), `receiving` " +
					"(`receiving_mx`) and `tracking` (the `tracking` CNAME). The advisory `tracking_caa` " +
					"record is never waited for. Each value needs records on the domain, checked before " +
					"verification is requested: `receiving` needs receiving enabled and `tracking` a " +
					"`tracking_subdomain`. At least one value; the default is `[\"sending\"]`. Changing it " +
					"forces a new verification.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{types.StringValue(waitSending)})),
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(waitForOptions...)),
				},
				PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
			},
			"scope": schema.SetAttribute{
				MarkdownDescription: scopeDescription + " With `forge`, the wait ends once every Forge record " +
					"`wait_for` covers is `verified`, whatever the domain's `status` (enabling Forge makes a " +
					"verified domain `partially_verified`); the other records `wait_for` covers must already be " +
					"verified (or pending), since the check leaves them as they are. Changing it forces a new " +
					"verification.",
				Optional:      true,
				ElementType:   types.StringType,
				Validators:    scopeValidators(),
				PlanModifiers: []planmodifier.Set{setplanmodifier.RequiresReplace()},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The domain's verification status as of the last refresh: `verified` " +
					"once created (with `scope = [\"forge\"]`, possibly `partially_verified`), later possibly `not_started`, `pending`, `partially_verified`, " +
					"`partially_failed` or `failed` if Resend's view of the records changes. A change does " +
					"not verify again; use `terraform apply -replace` for that.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"verified_at": schema.StringAttribute{
				MarkdownDescription: "When the provider saw the verification complete, in RFC 3339 format (UTC).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"timeouts": to,
		},
	}
}

func (r *domainVerificationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *domainVerificationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainVerificationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, defaultVerificationTimeout)
	resp.Diagnostics.Append(diags...)
	var waitFor []string
	resp.Diagnostics.Append(plan.WaitFor.ElementsAs(ctx, &waitFor, false)...)
	opts, diags := verifyOptions(ctx, plan.Scope)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.DomainID.ValueString()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// stopped reports a timeout or a cancellation (Ctrl-C) after ctx is done.
	stopped := func(last *resend.Domain) {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			resp.Diagnostics.AddError("Domain verification timed out", verificationTimeoutDetail(id, last, timeout))
			return
		}
		resp.Diagnostics.AddError("Domain verification cancelled",
			"Terraform was interrupted while waiting for Resend to verify domain "+id+". Nothing was saved to "+
				"state, so the next apply starts verifying again.")
	}

	// Check that wait_for has something to wait for before asking Resend to
	// verify anything.
	d, err := r.client.SDK.Domains.GetWithContext(ctx, url.PathEscape(id))
	if err != nil {
		if ctx.Err() != nil {
			stopped(nil)
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading domain", err)
		return
	}
	if missing := capabilitiesWithoutRecords(d.Records, waitFor); len(missing) > 0 {
		resp.Diagnostics.AddAttributeError(pathWaitFor, "Nothing to wait for",
			fmt.Sprintf("wait_for includes %s, but domain %s has no %s records. Set it up on the domain "+
				"(capabilities.receiving = \"enabled\" for receiving, a tracking_subdomain for tracking), or "+
				"remove it from wait_for.",
				strings.Join(missing, " and "), d.Name, strings.Join(missing, " or ")))
		return
	}
	if len(opts.Scope) > 0 {
		if !coversForgeRecord(d.Records, waitFor) {
			resp.Diagnostics.AddAttributeError(pathWaitFor, "Nothing to wait for",
				fmt.Sprintf("scope = [\"forge\"] checks only the Forge records, but wait_for covers none of "+
					"domain %s's: the Forge return-path CNAME (sending) or the receiving MX (receiving). Add "+
					"\"sending\" or \"receiving\" to wait_for, or remove scope.", d.Name))
			return
		}
		if stuck := recordsOutsideScope(d.Records, waitFor); len(stuck) > 0 {
			resp.Diagnostics.AddAttributeError(path.Root("scope"), "Records outside the scope are not verified",
				fmt.Sprintf("scope = [\"forge\"] checks only the Forge records, but wait_for also covers these "+
					"records of domain %s, which are not verified and which a Forge-only check leaves as they are:"+
					"\n\n%s\n\nRemove scope to verify every record, or remove their capability from wait_for.",
					d.Name, strings.Join(stuck, "\n")))
			return
		}
	}

	// Resend may check the records only when asked to, and a resolver that
	// looked them up before they were published can cache the miss for a
	// while. So verification is requested again every reverifyInterval, and
	// a failed status is not final until the timeout.
	if _, err := r.client.SDK.Domains.VerifyWithOptions(ctx, url.PathEscape(id), opts); err != nil {
		if ctx.Err() != nil {
			stopped(nil)
			return
		}
		tfx.AddError(&resp.Diagnostics, "Requesting domain verification", err)
		return
	}
	lastVerify := time.Now()

	// State is saved only on success. On failure the resource is not created,
	// so the next apply requests verification again.
	var last *resend.Domain
	for {
		d, err := r.client.SDK.Domains.GetWithContext(ctx, url.PathEscape(id))
		if err != nil {
			if ctx.Err() != nil {
				stopped(last)
				return
			}
			tfx.AddError(&resp.Diagnostics, "Reading domain during verification", err)
			return
		}
		last = &d
		if verificationComplete(d, waitFor, len(opts.Scope) > 0) {
			plan.ID = types.StringValue(id)
			plan.Status = types.StringValue(d.Status)
			plan.VerifiedAt = types.StringValue(time.Now().UTC().Format(time.RFC3339))
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			return
		}
		if time.Since(lastVerify) >= reverifyInterval {
			// The first request succeeded, so asking again is only a nudge:
			// an error here is logged and the request is retried at the
			// next interval. The verify POST has no Idempotency-Key, so the
			// transport does not retry a 5xx or network error on it.
			if _, err := r.client.SDK.Domains.VerifyWithOptions(ctx, url.PathEscape(id), opts); err != nil {
				if ctx.Err() != nil {
					stopped(last)
					return
				}
				summary, detail := resendx.Describe(err)
				tflog.Warn(ctx, "Requesting domain verification again failed; retrying at the next interval", map[string]any{
					"domain_id": id,
					"error":     summary + ": " + detail,
				})
			}
			lastVerify = time.Now()
		}
		select {
		case <-ctx.Done():
			stopped(last)
			return
		case <-time.After(pollInterval):
		}
	}
}

func (r *domainVerificationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainVerificationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	d, err := r.client.SDK.Domains.GetWithContext(ctx, url.PathEscape(state.DomainID.ValueString()))
	if resendx.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading domain", err)
		return
	}
	state.Status = types.StringValue(d.Status)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update only changes timeouts: every other argument forces replacement.
func (r *domainVerificationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan domainVerificationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only removes the resource from state: there is nothing to undo.
func (r *domainVerificationResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
}

// recordCapability returns the wait_for value whose records include r, or ""
// for kinds of record no wait_for value covers (TrackingCAA and kinds this
// provider does not know).
func recordCapability(r resend.Record) string {
	switch r.Record {
	case resend.RecordTypeSPF, resend.RecordTypeDKIM:
		return waitSending
	case "Receiving":
		return waitReceiving
	case resend.RecordTypeTracking:
		return waitTracking
	}
	// TrackingCAA is advisory: Resend may return it, but verification never
	// waits for it.
	return ""
}

// verificationComplete reports whether verification is done. Unscoped, the
// domain must be verified and so must every record of the capabilities in
// waitFor. With the forge scope, every Forge record (see isForgeRecord) of
// those capabilities must be verified, whatever the domain's status: Resend
// makes a verified domain partially_verified when Forge is enabled and does
// not document whether it becomes verified again.
func verificationComplete(d resend.Domain, waitFor []string, forgeScope bool) bool {
	if !forgeScope && d.Status != resend.DomainStatusVerified {
		return false
	}
	for _, rec := range d.Records {
		if forgeScope && !isForgeRecord(rec) {
			continue
		}
		if slices.Contains(waitFor, recordCapability(rec)) && rec.Status != resend.DomainRecordStatusVerified {
			return false
		}
	}
	return true
}

// coversForgeRecord reports whether any Forge record belongs to a capability
// in waitFor.
func coversForgeRecord(records []resend.Record, waitFor []string) bool {
	return slices.ContainsFunc(records, func(r resend.Record) bool {
		return isForgeRecord(r) && slices.Contains(waitFor, recordCapability(r))
	})
}

// capabilitiesWithoutRecords returns the values of waitFor, in order, that no
// record of the domain belongs to.
func capabilitiesWithoutRecords(records []resend.Record, waitFor []string) []string {
	var missing []string
	for _, c := range waitForOptions {
		if !slices.Contains(waitFor, c) {
			continue
		}
		if !slices.ContainsFunc(records, func(r resend.Record) bool { return recordCapability(r) == c }) {
			missing = append(missing, c)
		}
	}
	return missing
}

// recordsOutsideScope lists, one "key: name type value (status)" per line by
// key, the records of the capabilities in waitFor that a forge-scoped verify
// does not check and that are neither verified nor pending, so would never
// become verified.
func recordsOutsideScope(records []resend.Record, waitFor []string) []string {
	keyed := KeyRecords(records)
	var lines []string
	for _, k := range slices.Sorted(maps.Keys(keyed)) {
		rec := keyed[k]
		if isForgeRecord(rec) || !slices.Contains(waitFor, recordCapability(rec)) ||
			rec.Status == resend.DomainRecordStatusVerified || rec.Status == resend.DomainRecordStatusPending {
			continue
		}
		lines = append(lines, fmt.Sprintf("  %s: %s %s %s (%s)", k, rec.Name, rec.Type, rec.Value, rec.Status))
	}
	return lines
}

// unverifiedRecordsDetail lists the domain's records that are not verified,
// one "key: name type value (status)" per line, by key. The lines are
// indented, so Terraform does not wrap them.
func unverifiedRecordsDetail(d resend.Domain) string {
	keyed := KeyRecords(d.Records)
	var lines []string
	for _, k := range slices.Sorted(maps.Keys(keyed)) {
		rec := keyed[k]
		if rec.Status == resend.DomainRecordStatusVerified {
			continue
		}
		lines = append(lines, fmt.Sprintf("  %s: %s %s %s (%s)", k, rec.Name, rec.Type, rec.Value, rec.Status))
	}
	if len(lines) == 0 {
		return fmt.Sprintf("Every record is verified, but the domain's status is %s.", d.Status)
	}
	return fmt.Sprintf("Domain status: %s. These records are not verified:\n\n%s\n\n"+
		"Check that they are published with your DNS provider exactly as shown, then apply again: "+
		"verification starts over, because nothing was saved to state.",
		d.Status, strings.Join(lines, "\n"))
}

func verificationTimeoutDetail(id string, last *resend.Domain, timeout time.Duration) string {
	if last == nil {
		return fmt.Sprintf("Resend did not verify domain %s within %s.", id, timeout)
	}
	return fmt.Sprintf("Resend did not verify domain %s within %s, although the provider asked it to "+
		"check the records again while it waited. DNS changes can take a while to propagate, and a resolver that looked a record up "+
		"before it was published can keep answering that it does not exist until its negative-caching time "+
		"runs out; a longer timeouts.create gives them more time.\n\n%s",
		last.Name, timeout, unverifiedRecordsDetail(*last))
}

// pathWaitFor is the path of wait_for, for diagnostics.
var pathWaitFor = path.Root("wait_for")
