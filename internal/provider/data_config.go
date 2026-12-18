// data_config.go - nextcloud_user_oidc_provider and nextcloud_external_storage
// data sources: reference configuration created outside Terraform (occ
// scripts, the web UI).
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure        = &oidcProviderDataSource{}
	_ datasource.DataSourceWithConfigure        = &externalStorageDataSource{}
	_ datasource.DataSourceWithConfigValidators = &externalStorageDataSource{}
)

// --- nextcloud_user_oidc_provider

type oidcProviderDataSource struct{ dataSourceBase }

type oidcProviderDataModel struct {
	Identifier          types.String `tfsdk:"identifier"`
	ProviderID          types.Int64  `tfsdk:"provider_id"`
	ClientID            types.String `tfsdk:"client_id"`
	DiscoveryEndpoint   types.String `tfsdk:"discovery_endpoint"`
	EndSessionEndpoint  types.String `tfsdk:"end_session_endpoint"`
	Scope               types.String `tfsdk:"scope"`
	UniqueUID           types.Bool   `tfsdk:"unique_uid"`
	MappingUID          types.String `tfsdk:"mapping_uid"`
	GroupProvisioning   types.Bool   `tfsdk:"group_provisioning"`
	GroupWhitelistRegex types.String `tfsdk:"group_whitelist_regex"`
	SettingsJSON        types.String `tfsdk:"settings_json"`
}

func NewUserOIDCProviderDataSource() datasource.DataSource { return &oidcProviderDataSource{} }

func (d *oidcProviderDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_oidc_provider"
}

func (d *oidcProviderDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a user_oidc provider by its identifier — e.g. one created by `occ user_oidc:provider` — mainly to get its provider_id for nextcloud_user_oidc_user. The client secret is never returned. Requires the user_oidc app and an administrator account.",
		Attributes: map[string]schema.Attribute{
			"identifier":            schema.StringAttribute{Required: true, Description: "Provider identifier (the name on the login button)."},
			"provider_id":           schema.Int64Attribute{Computed: true, Description: "Numeric id."},
			"client_id":             schema.StringAttribute{Computed: true, Description: "OAuth2 client id."},
			"discovery_endpoint":    schema.StringAttribute{Computed: true, Description: "Discovery document URL."},
			"end_session_endpoint":  schema.StringAttribute{Computed: true, Description: "End session endpoint, null when unset."},
			"scope":                 schema.StringAttribute{Computed: true, Description: "Requested scopes."},
			"unique_uid":            schema.BoolAttribute{Computed: true, Description: "Whether user ids are hashed."},
			"mapping_uid":           schema.StringAttribute{Computed: true, Description: "Claim used as the user id (\"\" = sub)."},
			"group_provisioning":    schema.BoolAttribute{Computed: true, Description: "Whether groups are synced from the token."},
			"group_whitelist_regex": schema.StringAttribute{Computed: true, Description: "Regex limiting the synced groups."},
			"settings_json":         schema.StringAttribute{Computed: true, Description: "Every setting, as the API returns them (JSON object; use jsondecode())."},
		},
	}
}

func (d *oidcProviderDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg oidcProviderDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := d.client.GetOIDCProviderByIdentifier(ctx, cfg.Identifier.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading OIDC provider", err.Error())
		return
	}
	if p == nil {
		resp.Diagnostics.AddError("OIDC provider not found", fmt.Sprintf("No user_oidc provider %q.", cfg.Identifier.ValueString()))
		return
	}
	settings, err := json.Marshal(p.Settings)
	if err != nil {
		resp.Diagnostics.AddError("Error encoding settings", err.Error())
		return
	}
	setting := func(key string) any { return p.Settings[key] }
	str := func(key string) types.String {
		s, _ := setting(key).(string)
		return types.StringValue(s)
	}
	boolean := func(key string, def bool) types.Bool {
		if b, ok := settingBool(setting(key)); ok && setting(key) != nil {
			return types.BoolValue(b)
		}
		return types.BoolValue(def)
	}

	cfg.ProviderID = types.Int64Value(p.ID)
	cfg.ClientID = types.StringValue(p.ClientID)
	cfg.DiscoveryEndpoint = types.StringValue(p.DiscoveryEndpoint)
	cfg.EndSessionEndpoint = stringPtrValue(p.EndSessionEndpoint)
	cfg.Scope = types.StringValue(p.Scope)
	cfg.UniqueUID = boolean("uniqueUid", true)
	cfg.MappingUID = str("mappingUid")
	cfg.GroupProvisioning = boolean("groupProvisioning", false)
	cfg.GroupWhitelistRegex = str("groupWhitelistRegex")
	cfg.SettingsJSON = types.StringValue(string(settings))
	resp.Diagnostics.Append(resp.State.Set(ctx, cfg)...)
}

// --- nextcloud_external_storage

type externalStorageDataSource struct{ dataSourceBase }

type externalStorageDataModel struct {
	StorageID        types.Int64  `tfsdk:"storage_id"`
	MountPoint       types.String `tfsdk:"mount_point"`
	Backend          types.String `tfsdk:"backend"`
	AuthMechanism    types.String `tfsdk:"auth_mechanism"`
	ApplicableUsers  []string     `tfsdk:"applicable_users"`
	ApplicableGroups []string     `tfsdk:"applicable_groups"`
	ReadOnly         types.Bool   `tfsdk:"read_only"`
	EnableSharing    types.Bool   `tfsdk:"enable_sharing"`
}

func NewExternalStorageDataSource() datasource.DataSource { return &externalStorageDataSource{} }

func (d *externalStorageDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_external_storage"
}

func (d *externalStorageDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a global external storage, by id or by mount point — e.g. one created by an `occ files_external:create` script, to share its sub-folders with nextcloud_share. Any backend. Requires the files_external app and an administrator account.",
		Attributes: map[string]schema.Attribute{
			"storage_id":        schema.Int64Attribute{Optional: true, Computed: true, Description: "Storage id (\"Mount ID\" in `occ files_external:list`). Exactly one of storage_id or mount_point."},
			"mount_point":       schema.StringAttribute{Optional: true, Computed: true, Description: "Mount point, with a leading slash (e.g. \"/Projects\"). Fails if several storages share it — use storage_id then."},
			"backend":           schema.StringAttribute{Computed: true, Description: "Backend id (\"amazons3\", \"local\", \"smb\"...)."},
			"auth_mechanism":    schema.StringAttribute{Computed: true, Description: "Authentication mechanism id."},
			"applicable_users":  schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Users who see the mount, sorted."},
			"applicable_groups": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Groups who see the mount, sorted. Both empty = everyone."},
			"read_only":         schema.BoolAttribute{Computed: true, Description: "Mounted read-only."},
			"enable_sharing":    schema.BoolAttribute{Computed: true, Description: "Sharing allowed inside the mount."},
		},
	}
}

func (d *externalStorageDataSource) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("storage_id"), path.MatchRoot("mount_point")),
	}
}

func (d *externalStorageDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg externalStorageDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := d.client.ListExternalStorages(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing external storages", err.Error())
		return
	}
	var matches []client.ExternalStorage
	for _, s := range list {
		if (!cfg.StorageID.IsNull() && s.ID == cfg.StorageID.ValueInt64()) ||
			(!cfg.MountPoint.IsNull() && s.MountPoint == cfg.MountPoint.ValueString()) {
			matches = append(matches, s)
		}
	}
	switch len(matches) {
	case 0:
		resp.Diagnostics.AddError("External storage not found", "No global external storage matches.")
		return
	case 1:
	default:
		ids := make([]string, len(matches))
		for i, s := range matches {
			ids[i] = fmt.Sprint(s.ID)
		}
		sort.Strings(ids)
		resp.Diagnostics.AddError("Several external storages match",
			fmt.Sprintf("Storages %s are all mounted at %s; select one with storage_id.", strings.Join(ids, ", "), cfg.MountPoint.ValueString()))
		return
	}

	s := matches[0]
	var diags = resp.Diagnostics
	cfg.StorageID = types.Int64Value(s.ID)
	cfg.MountPoint = types.StringValue(s.MountPoint)
	cfg.Backend = types.StringValue(s.Backend)
	cfg.AuthMechanism = types.StringValue(s.AuthMechanism)
	cfg.ApplicableUsers = sortedStrings(s.ApplicableUsers)
	cfg.ApplicableGroups = sortedStrings(s.ApplicableGroups)
	cfg.ReadOnly = optBool(s.MountOptions, "readonly", false, &diags)
	cfg.EnableSharing = optBool(s.MountOptions, "enable_sharing", false, &diags)
	resp.Diagnostics = diags
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, cfg)...)
}
