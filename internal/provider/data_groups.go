// data_groups.go - nextcloud_group and nextcloud_groups data sources
package provider

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSourceWithConfigure = &groupDataSource{}
	_ datasource.DataSourceWithConfigure = &groupsDataSource{}
)

// --- nextcloud_group

type groupDataSource struct{ dataSourceBase }

type groupDataModel struct {
	GroupID     types.String `tfsdk:"group_id"`
	DisplayName types.String `tfsdk:"display_name"`
	UserCount   types.Int64  `tfsdk:"user_count"`
	Disabled    types.Bool   `tfsdk:"disabled"`
	Members     []string     `tfsdk:"members"`
}

func NewGroupDataSource() datasource.DataSource { return &groupDataSource{} }

func (d *groupDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (d *groupDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing group and its members — e.g. a group provisioned by an identity provider, to check it exists before sharing with it. Fails if the group doesn't exist. Requires an administrator account.",
		Attributes: map[string]schema.Attribute{
			"group_id":     schema.StringAttribute{Required: true, Description: "Group id."},
			"display_name": schema.StringAttribute{Computed: true, Description: "Display name."},
			"user_count":   schema.Int64Attribute{Computed: true, Description: "Number of members."},
			"disabled":     schema.BoolAttribute{Computed: true, Description: "Whether the group is disabled."},
			"members":      schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Member user ids, sorted."},
		},
	}
}

func (d *groupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg groupDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := cfg.GroupID.ValueString()
	g, err := d.client.GetGroup(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading group", err.Error())
		return
	}
	if g == nil {
		resp.Diagnostics.AddError("Group not found", fmt.Sprintf("No group %q.", id))
		return
	}
	members, _, err := d.client.GetGroupMembers(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading group members", err.Error())
		return
	}
	cfg.DisplayName = types.StringValue(g.DisplayName)
	cfg.UserCount = types.Int64Value(g.UserCount)
	cfg.Disabled = types.BoolValue(bool(g.Disabled))
	cfg.Members = sortedStrings(members)
	resp.Diagnostics.Append(resp.State.Set(ctx, cfg)...)
}

// --- nextcloud_groups

type groupsDataSource struct{ dataSourceBase }

type groupsItemModel struct {
	GroupID     types.String `tfsdk:"group_id"`
	DisplayName types.String `tfsdk:"display_name"`
	UserCount   types.Int64  `tfsdk:"user_count"`
	Disabled    types.Bool   `tfsdk:"disabled"`
}

type groupsDataModel struct {
	Search types.String      `tfsdk:"search"`
	Groups []groupsItemModel `tfsdk:"groups"`
}

func NewGroupsDataSource() datasource.DataSource { return &groupsDataSource{} }

func (d *groupsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_groups"
}

func (d *groupsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists groups, optionally filtered by a search string. Requires an administrator account.",
		Attributes: map[string]schema.Attribute{
			"search": schema.StringAttribute{
				Optional:    true,
				Description: "Substring matched against group ids and display names. Unset = every group.",
			},
			"groups": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching groups, sorted by group_id.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"group_id":     schema.StringAttribute{Computed: true, Description: "Group id."},
					"display_name": schema.StringAttribute{Computed: true, Description: "Display name."},
					"user_count":   schema.Int64Attribute{Computed: true, Description: "Number of members."},
					"disabled":     schema.BoolAttribute{Computed: true, Description: "Whether the group is disabled."},
				}},
			},
		},
	}
}

func (d *groupsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg groupsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groups, err := d.client.ListGroups(ctx, cfg.Search.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing groups", err.Error())
		return
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	cfg.Groups = make([]groupsItemModel, 0, len(groups))
	for _, g := range groups {
		cfg.Groups = append(cfg.Groups, groupsItemModel{
			GroupID:     types.StringValue(g.ID),
			DisplayName: types.StringValue(g.DisplayName),
			UserCount:   types.Int64Value(g.UserCount),
			Disabled:    types.BoolValue(bool(g.Disabled)),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cfg)...)
}
