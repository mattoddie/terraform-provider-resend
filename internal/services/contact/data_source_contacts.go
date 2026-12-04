package contact

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*contactsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*contactsDataSource)(nil)
)

// NewContactsDataSource returns the resend_contacts data source.
func NewContactsDataSource() datasource.DataSource { return &contactsDataSource{} }

type contactsDataSource struct {
	client *clients.Clients
}

type contactsDataSourceModel struct {
	SegmentID types.String `tfsdk:"segment_id"`
	Contacts  types.List   `tfsdk:"contacts"`
}

// contactsItem is a contact as list endpoints return it, without properties.
type contactsItem struct {
	ID           types.String `tfsdk:"id"`
	Email        types.String `tfsdk:"email"`
	FirstName    types.String `tfsdk:"first_name"`
	LastName     types.String `tfsdk:"last_name"`
	Unsubscribed types.Bool   `tfsdk:"unsubscribed"`
	CreatedAt    types.String `tfsdk:"created_at"`
}

func contactsItemFrom(c resend.Contact) contactsItem {
	return contactsItem{
		ID:           types.StringValue(c.Id),
		Email:        types.StringValue(c.Email),
		FirstName:    nameValue(c.FirstName),
		LastName:     nameValue(c.LastName),
		Unsubscribed: types.BoolValue(c.Unsubscribed),
		CreatedAt:    types.StringValue(c.CreatedAt),
	}
}

var contactsItemAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"email":        types.StringType,
	"first_name":   types.StringType,
	"last_name":    types.StringType,
	"unsubscribed": types.BoolType,
	"created_at":   types.StringType,
}

func (d *contactsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contacts"
}

func (d *contactsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's contacts, or one segment's, newest first, one request per " +
			"100 contacts. The list has no properties; use the `resend_contact` data source for those.",
		Attributes: map[string]schema.Attribute{
			"segment_id": schema.StringAttribute{
				MarkdownDescription: "Only list contacts in this segment. Omit to list all.",
				Optional:            true,
			},
			"contacts": schema.ListNestedAttribute{
				MarkdownDescription: "The contacts, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":           schema.StringAttribute{MarkdownDescription: "The ID of the contact.", Computed: true},
					"email":        schema.StringAttribute{MarkdownDescription: "The contact's email, lower-cased.", Computed: true},
					"first_name":   schema.StringAttribute{MarkdownDescription: "The contact's first name; null if none.", Computed: true},
					"last_name":    schema.StringAttribute{MarkdownDescription: "The contact's last name; null if none.", Computed: true},
					"unsubscribed": schema.BoolAttribute{MarkdownDescription: "Whether the contact is unsubscribed from all broadcasts.", Computed: true},
					"created_at":   schema.StringAttribute{MarkdownDescription: "When the contact was created, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *contactsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *contactsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config contactsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	contacts, err := listContacts(ctx, d.client.SDK, config.SegmentID.ValueString(), 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing contacts", err)
		return
	}
	items := []contactsItem{}
	for _, c := range contacts {
		items = append(items, contactsItemFrom(c))
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: contactsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	config.Contacts = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
