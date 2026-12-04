package account

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*oauthGrantsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*oauthGrantsDataSource)(nil)
)

// NewOAuthGrantsDataSource returns the resend_oauth_grants data source.
func NewOAuthGrantsDataSource() datasource.DataSource { return &oauthGrantsDataSource{} }

type oauthGrantsDataSource struct {
	client *clients.Clients
}

type oauthClientModel struct {
	Name    types.String `tfsdk:"name"`
	LogoURI types.String `tfsdk:"logo_uri"`
}

type oauthGrantModel struct {
	ID            types.String     `tfsdk:"id"`
	ClientID      types.String     `tfsdk:"client_id"`
	Client        oauthClientModel `tfsdk:"client"`
	Scopes        []types.String   `tfsdk:"scopes"`
	CreatedAt     types.String     `tfsdk:"created_at"`
	RevokedAt     types.String     `tfsdk:"revoked_at"`
	RevokedReason types.String     `tfsdk:"revoked_reason"`
}

type oauthGrantsModel struct {
	Grants []oauthGrantModel `tfsdk:"grants"`
}

func (d *oauthGrantsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_grants"
}

func (d *oauthGrantsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(d string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: d, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's OAuth grants (third-party applications given access), including " +
			"revoked ones. Revoke one with `resend_oauth_grant_revoke`.",
		Attributes: map[string]schema.Attribute{
			"grants": schema.ListNestedAttribute{
				MarkdownDescription: "The grants, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":        str("The ID of the grant."),
					"client_id": str("The OAuth client ID of the application."),
					"client": schema.SingleNestedAttribute{
						MarkdownDescription: "The application.",
						Computed:            true,
						Attributes: map[string]schema.Attribute{
							"name":     str("The application's name."),
							"logo_uri": str("The URL of the application's logo; null if it has none."),
						},
					},
					"scopes": schema.ListAttribute{
						MarkdownDescription: "The scopes the application was granted.",
						ElementType:         types.StringType,
						Computed:            true,
					},
					"created_at":     str("When the grant was made, as the API returns it."),
					"revoked_at":     str("When the grant was revoked, as the API returns it; null while it is active."),
					"revoked_reason": str("Why the grant was revoked; null while it is active."),
				}},
			},
		},
	}
}

func (d *oauthGrantsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *oauthGrantsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	grants, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.OAuthGrant, bool, error) {
		r, err := d.client.SDK.OAuthGrants.ListWithOptions(ctx, opts)
		return r.Data, r.HasMore, err
	}, func(g resend.OAuthGrant) string { return g.Id })
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing OAuth grants", err)
		return
	}
	state := oauthGrantsModel{Grants: []oauthGrantModel{}}
	for _, g := range grants {
		scopes := []types.String{}
		for _, s := range g.Scopes {
			scopes = append(scopes, types.StringValue(s))
		}
		state.Grants = append(state.Grants, oauthGrantModel{
			ID:            types.StringValue(g.Id),
			ClientID:      types.StringValue(g.ClientId),
			Client:        oauthClientModel{Name: types.StringValue(g.Client.Name), LogoURI: types.StringPointerValue(g.Client.LogoUri)},
			Scopes:        scopes,
			CreatedAt:     types.StringValue(g.CreatedAt),
			RevokedAt:     types.StringPointerValue(g.RevokedAt),
			RevokedReason: types.StringPointerValue(g.RevokedReason),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
