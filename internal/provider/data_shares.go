// data_shares.go - nextcloud_shares data source
package provider

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var _ datasource.DataSourceWithConfigure = &sharesDataSource{}

type sharesDataSource struct{ dataSourceBase }

type shareItemModel struct {
	ID          types.String `tfsdk:"id"`
	ShareType   types.String `tfsdk:"share_type"`
	ShareWith   types.String `tfsdk:"share_with"`
	Permissions types.Int64  `tfsdk:"permissions"`
	ExpireDate  types.String `tfsdk:"expire_date"`
	Label       types.String `tfsdk:"label"`
	URL         types.String `tfsdk:"url"`
	Owner       types.String `tfsdk:"owner"`
}

type sharesDataModel struct {
	Path   types.String     `tfsdk:"path"`
	Shares []shareItemModel `tfsdk:"shares"`
}

func NewSharesDataSource() datasource.DataSource { return &sharesDataSource{} }

func (d *sharesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_shares"
}

func (d *sharesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the shares of one file or folder, as seen by the provider's account (its own shares) — e.g. to audit them, or to find the id of a share to import into nextcloud_share. Fails if the path doesn't exist for that account.",
		Attributes: map[string]schema.Attribute{
			"path": schema.StringAttribute{Required: true, Description: "Path of the item as the provider's account sees it, with a leading slash."},
			"shares": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Shares of exactly that item (not of its contents), sorted by id.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":          schema.StringAttribute{Computed: true, Description: "Share id."},
					"share_type":  schema.StringAttribute{Computed: true, Description: "\"user\", \"group\", \"link\", or \"type_<n>\" for types nextcloud_share doesn't manage (email, federated, team...)."},
					"share_with":  schema.StringAttribute{Computed: true, Description: "Recipient, null for links."},
					"permissions": schema.Int64Attribute{Computed: true, Description: "Permission bits (see nextcloud_share)."},
					"expire_date": schema.StringAttribute{Computed: true, Description: "Expiration date (YYYY-MM-DD), null when none."},
					"label":       schema.StringAttribute{Computed: true, Description: "Link label, null when none."},
					"url":         schema.StringAttribute{Computed: true, Description: "Public URL (links), null otherwise."},
					"owner":       schema.StringAttribute{Computed: true, Description: "Owner of the share."},
				}},
			},
		},
	}
}

func (d *sharesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg sharesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	shares, err := d.client.ListSharesForPath(ctx, cfg.Path.ValueString())
	if err != nil {
		detail := err.Error()
		if client.IsNotFound(err) {
			detail = fmt.Sprintf("%q doesn't exist for the provider's account.\n\n%s", cfg.Path.ValueString(), detail)
		}
		resp.Diagnostics.AddError("Error listing shares", detail)
		return
	}
	sort.Slice(shares, func(i, j int) bool {
		a, _ := strconv.Atoi(shares[i].ID)
		b, _ := strconv.Atoi(shares[j].ID)
		return a < b
	})
	cfg.Shares = make([]shareItemModel, 0, len(shares))
	for _, s := range shares {
		typeName, ok := shareTypeName(s.ShareType)
		if !ok {
			typeName = fmt.Sprintf("type_%d", s.ShareType)
		}
		item := shareItemModel{
			ID:          types.StringValue(s.ID),
			ShareType:   types.StringValue(typeName),
			ShareWith:   stringOrNull(s.ShareWith),
			Permissions: types.Int64Value(s.Permissions),
			ExpireDate:  types.StringNull(),
			Label:       stringOrNull(s.Label),
			URL:         stringOrNull(s.URL),
			Owner:       types.StringValue(s.UIDOwner),
		}
		if typeName == shareTypeLink {
			item.ShareWith = types.StringNull() // "redacted" when password-protected
		}
		if len(s.Expiration) >= 10 {
			item.ExpireDate = types.StringValue(s.Expiration[:10])
		}
		cfg.Shares = append(cfg.Shares, item)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cfg)...)
}
