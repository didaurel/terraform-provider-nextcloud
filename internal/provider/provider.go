// provider.go - Nextcloud provider definition
//
// This file contains the provider's core logic:
// - Configuration (URL, credentials)
// - List of resources and data sources
// - API client initialization
package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

// Ensures NextcloudProvider implements the provider.Provider interface
var _ provider.Provider = &NextcloudProvider{}

// NextcloudProvider defines the Terraform provider for Nextcloud
type NextcloudProvider struct {
	// version is the provider version, injected at build time
	version string
}

// NextcloudProviderModel describes the provider configuration data
// These fields map to the "provider" block in the .tf file
type NextcloudProviderModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Username types.String `tfsdk:"username"`
	Password types.String `tfsdk:"password"`
	Headers  types.Map    `tfsdk:"headers"`
}

// New creates a new provider instance
// This function is called by main.go
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &NextcloudProvider{
			version: version,
		}
	}
}

// Metadata returns the provider metadata (name)
func (p *NextcloudProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	// TypeName is used as the prefix for all resources (nextcloud_user, ...)
	resp.TypeName = "nextcloud"
	resp.Version = p.version
}

// Schema defines the provider's configuration schema
func (p *NextcloudProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Terraform provider for managing Nextcloud resources through the OCS API.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Description: "Root URL of the Nextcloud instance (e.g. https://cloud.example.com), without /ocs/... Can also be set via the NEXTCLOUD_ENDPOINT environment variable.",
				Optional:    true,
			},
			"username": schema.StringAttribute{
				Description: "Login of an account allowed to perform the managed operations (an administrator for most resources). Can also be set via the NEXTCLOUD_USERNAME environment variable.",
				Optional:    true,
			},
			"password": schema.StringAttribute{
				Description: "Password for that account. An app password (Settings > Security > Devices & sessions) is strongly recommended over the account's real password: it can be revoked independently and keeps working with two-factor authentication. Can also be set via the NEXTCLOUD_PASSWORD environment variable.",
				Optional:    true,
				Sensitive:   true,
			},
			"headers": schema.MapAttribute{
				Description: "Custom headers added to every API request (e.g. a bypass token for an auth proxy in front of Nextcloud). Marked sensitive since these commonly carry credentials. Applied after this provider's own headers, so a matching key (e.g. 'Authorization') overrides them — intentional, to support proxies that require exactly those headers.",
				Optional:    true,
				Sensitive:   true,
				ElementType: types.StringType,
			},
		},
	}
}

// Configure initializes the provider with the given configuration
// This method is called once at the start of a Terraform run
func (p *NextcloudProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config NextcloudProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// An unknown value's ValueString() is "" like a genuinely-unset one, so
	// without these checks stringOrEnv below would silently fall through to
	// the environment variable, or to a misleading "Missing ..." error that
	// doesn't mention the real cause.
	for attr, v := range map[string]types.String{
		"endpoint": config.Endpoint,
		"username": config.Username,
		"password": config.Password,
	} {
		if v.IsUnknown() {
			resp.Diagnostics.AddAttributeError(
				path.Root(attr),
				fmt.Sprintf("Unknown Nextcloud %s", attr),
				fmt.Sprintf("The provider cannot create the Nextcloud API client as there is an unknown configuration value for %s. Set it statically, or apply the source resource first (e.g. with -target).", attr),
			)
		}
	}
	if config.Headers.IsUnknown() || mapHasUnknownElement(config.Headers) {
		resp.Diagnostics.AddAttributeError(
			path.Root("headers"),
			"Unknown Nextcloud API Header Value",
			"The provider cannot create the Nextcloud API client as there is an unknown configuration value for headers. Set it statically, or apply the source resource first (e.g. with -target).",
		)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := stringOrEnv(config.Endpoint, "NEXTCLOUD_ENDPOINT")
	username := stringOrEnv(config.Username, "NEXTCLOUD_USERNAME")
	password := stringOrEnv(config.Password, "NEXTCLOUD_PASSWORD")

	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing Endpoint",
			"The provider requires the Nextcloud root URL, set either via the 'endpoint' attribute or the NEXTCLOUD_ENDPOINT environment variable.")
	}
	if username == "" {
		resp.Diagnostics.AddAttributeError(path.Root("username"), "Missing Username",
			"The provider requires a username, set either via the 'username' attribute or the NEXTCLOUD_USERNAME environment variable.")
	}
	if password == "" {
		resp.Diagnostics.AddAttributeError(path.Root("password"), "Missing Password",
			"The provider requires a password (preferably an app password), set either via the 'password' attribute or the NEXTCLOUD_PASSWORD environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	// A non-HTTPS endpoint sends the Basic auth credentials on every request
	// in clear text. Only a warning: http:// is legitimate for a local
	// throwaway instance (e.g. acceptance testing against a container).
	if !strings.HasPrefix(endpoint, "https://") {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("endpoint"),
			"Insecure Nextcloud Endpoint",
			fmt.Sprintf("The configured endpoint %q does not use https://. Credentials and any custom header will be sent in clear text. Use https:// unless this is a local/throwaway instance.", endpoint),
		)
	}

	c := client.New(endpoint, username, password)
	c.UserAgent = "terraform-provider-nextcloud/" + p.version

	if !config.Headers.IsNull() {
		headers, diags := extractStringMap(ctx, config.Headers)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		for key, value := range headers {
			c.AddHeader(key, value)
		}
	}

	resp.DataSourceData = c
	resp.ResourceData = c
}

// DataSources returns the list of available data sources
func (p *NextcloudProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewUserDataSource,
		NewUsersDataSource,
		NewGroupDataSource,
		NewGroupsDataSource,
		NewUserOIDCProviderDataSource,
		NewExternalStorageDataSource,
		NewSharesDataSource,
		NewServerInfoDataSource,
		NewAppsDataSource,
	}
}

// Resources returns the list of available resources
func (p *NextcloudProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewGroupResource,
		NewUserResource,
		NewGroupMembershipResource,
		NewUserOIDCProviderResource,
		NewUserOIDCUserResource,
		NewExternalStorageResource,
		NewShareResource,
		NewAppResource,
		NewAppConfigResource,
	}
}
