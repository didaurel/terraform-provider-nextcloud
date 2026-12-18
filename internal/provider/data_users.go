// data_users.go - nextcloud_user and nextcloud_users data sources
package provider

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure = &userDataSource{}
	_ datasource.DataSourceWithConfigure = &usersDataSource{}
)

type userDataModel struct {
	UserID      types.String `tfsdk:"user_id"`
	DisplayName types.String `tfsdk:"display_name"`
	Email       types.String `tfsdk:"email"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	Quota       types.String `tfsdk:"quota"`
	Groups      []string     `tfsdk:"groups"`
	Backend     types.String `tfsdk:"backend"`
	LastLogin   types.String `tfsdk:"last_login"`
}

func userData(u *client.User) (userDataModel, error) {
	bytes, err := u.Quota.Bytes()
	if err != nil {
		return userDataModel{}, err
	}
	return userDataModel{
		UserID:      types.StringValue(u.ID),
		DisplayName: types.StringValue(u.DisplayName),
		Email:       stringPtrValue(u.Email),
		Enabled:     types.BoolValue(u.Enabled),
		Quota:       types.StringValue(quotaFromBytes(bytes)),
		Groups:      sortedStrings(u.Groups),
		Backend:     types.StringValue(u.Backend),
		LastLogin:   lastLogin(u.LastLogin),
	}, nil
}

// userDataAttributes are the computed attributes shared by both data
// sources; user_id is added by each.
func userDataAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"display_name": schema.StringAttribute{Computed: true, Description: "Display name."},
		"email":        schema.StringAttribute{Computed: true, Description: "Email address, null when unset."},
		"enabled":      schema.BoolAttribute{Computed: true, Description: "Whether the account is enabled."},
		"quota":        schema.StringAttribute{Computed: true, Description: "Storage quota as a byte count (e.g. \"1073741824\" for 1 GB), or \"none\" for unlimited. nextcloud_user accepts both forms."},
		"groups":       schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Groups the user belongs to, sorted."},
		"backend":      schema.StringAttribute{Computed: true, Description: "Account backend: \"Database\" for a local account, \"user_oidc\" for an OpenID Connect account..."},
		"last_login":   schema.StringAttribute{Computed: true, Description: "Last login time (RFC 3339), null when the user never logged in."},
	}
}

// --- nextcloud_user

type userDataSource struct{ dataSourceBase }

func NewUserDataSource() datasource.DataSource { return &userDataSource{} }

func (d *userDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *userDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := userDataAttributes()
	attrs["user_id"] = schema.StringAttribute{
		Required:    true,
		Description: "User id. For a user_oidc account with unique_uid = true, the hashed id (see nextcloud_user_oidc_user.nextcloud_user_id).",
	}
	resp.Schema = schema.Schema{
		Description: "Reads an existing user, whatever its backend (local, user_oidc, LDAP...). Fails if the user doesn't exist. Requires an administrator (or a group administrator of the user's groups).",
		Attributes:  attrs,
	}
}

func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg userDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := d.client.GetUser(ctx, cfg.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading user", err.Error())
		return
	}
	if u == nil {
		resp.Diagnostics.AddError("User not found", fmt.Sprintf("No user %q.", cfg.UserID.ValueString()))
		return
	}
	m, err := userData(u)
	if err != nil {
		resp.Diagnostics.AddError("Error reading user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// --- nextcloud_users

type usersDataSource struct{ dataSourceBase }

type usersDataModel struct {
	Search types.String    `tfsdk:"search"`
	Users  []userDataModel `tfsdk:"users"`
}

func NewUsersDataSource() datasource.DataSource { return &usersDataSource{} }

func (d *usersDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_users"
}

func (d *usersDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := userDataAttributes()
	attrs["user_id"] = schema.StringAttribute{Computed: true, Description: "User id."}
	resp.Schema = schema.Schema{
		Description: "Lists users, optionally filtered by a search string. Requires an administrator account.",
		Attributes: map[string]schema.Attribute{
			"search": schema.StringAttribute{
				Optional:    true,
				Description: "Substring matched against user ids, display names and emails. Unset = every user.",
			},
			"users": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "Matching users, sorted by user_id.",
				NestedObject: schema.NestedAttributeObject{Attributes: attrs},
			},
		},
	}
}

func (d *usersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg usersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	users, err := d.client.ListUsers(ctx, cfg.Search.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing users", err.Error())
		return
	}
	sort.Slice(users, func(i, j int) bool { return users[i].ID < users[j].ID })
	cfg.Users = make([]userDataModel, 0, len(users))
	for i := range users {
		m, err := userData(&users[i])
		if err != nil {
			resp.Diagnostics.AddError("Error reading user", err.Error())
			return
		}
		cfg.Users = append(cfg.Users, m)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cfg)...)
}
