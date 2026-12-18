// data_server.go - nextcloud_server_info and nextcloud_apps data sources
package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSourceWithConfigure = &serverInfoDataSource{}
	_ datasource.DataSourceWithConfigure = &appsDataSource{}
)

// --- nextcloud_server_info

type serverInfoDataSource struct{ dataSourceBase }

type serverInfoDataModel struct {
	Version          types.String `tfsdk:"version"`
	VersionMajor     types.Int64  `tfsdk:"version_major"`
	VersionMinor     types.Int64  `tfsdk:"version_minor"`
	VersionMicro     types.Int64  `tfsdk:"version_micro"`
	Edition          types.String `tfsdk:"edition"`
	ExtendedSupport  types.Bool   `tfsdk:"extended_support"`
	CapabilitiesJSON types.String `tfsdk:"capabilities_json"`
}

func NewServerInfoDataSource() datasource.DataSource { return &serverInfoDataSource{} }

func (d *serverInfoDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server_info"
}

func (d *serverInfoDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the server's version and capabilities — e.g. to make configuration conditional on the Nextcloud version, or check a sharing capability.",
		Attributes: map[string]schema.Attribute{
			"version":           schema.StringAttribute{Computed: true, Description: "Version string (e.g. \"35.0.3\")."},
			"version_major":     schema.Int64Attribute{Computed: true, Description: "Major version."},
			"version_minor":     schema.Int64Attribute{Computed: true, Description: "Minor version."},
			"version_micro":     schema.Int64Attribute{Computed: true, Description: "Micro version."},
			"edition":           schema.StringAttribute{Computed: true, Description: "Edition (\"\" for the community edition)."},
			"extended_support":  schema.BoolAttribute{Computed: true, Description: "Whether extended support is enabled."},
			"capabilities_json": schema.StringAttribute{Computed: true, Description: "Every app's capabilities as returned by the API (JSON object keyed by app; use jsondecode()), e.g. jsondecode(...).files_sharing.public.password.enforced."},
		},
	}
}

func (d *serverInfoDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	caps, err := d.client.GetCapabilities(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading capabilities", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, serverInfoDataModel{
		Version:          types.StringValue(caps.Version.String),
		VersionMajor:     types.Int64Value(caps.Version.Major),
		VersionMinor:     types.Int64Value(caps.Version.Minor),
		VersionMicro:     types.Int64Value(caps.Version.Micro),
		Edition:          types.StringValue(caps.Version.Edition),
		ExtendedSupport:  types.BoolValue(caps.Version.ExtendedSupport),
		CapabilitiesJSON: types.StringValue(string(caps.Capabilities)),
	})...)
}

// --- nextcloud_apps

type appsDataSource struct{ dataSourceBase }

type appsDataModel struct {
	Enabled  []string `tfsdk:"enabled"`
	Disabled []string `tfsdk:"disabled"`
}

func NewAppsDataSource() datasource.DataSource { return &appsDataSource{} }

func (d *appsDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_apps"
}

func (d *appsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists installed apps — e.g. contains(data.nextcloud_apps.this.enabled, \"groupfolders\"). Requires an administrator account.",
		Attributes: map[string]schema.Attribute{
			"enabled":  schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Enabled app ids (for everyone or for some groups), sorted."},
			"disabled": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Installed but disabled app ids, sorted."},
		},
	}
}

func (d *appsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	enabled, err := d.client.ListApps(ctx, "enabled")
	if err != nil {
		resp.Diagnostics.AddError("Error listing apps", err.Error())
		return
	}
	disabled, err := d.client.ListApps(ctx, "disabled")
	if err != nil {
		resp.Diagnostics.AddError("Error listing apps", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, appsDataModel{
		Enabled:  sortedStrings(enabled),
		Disabled: sortedStrings(disabled),
	})...)
}
