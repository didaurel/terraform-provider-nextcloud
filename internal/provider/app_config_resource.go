// app_config_resource.go - nextcloud_app_config resource
//
// One app config value (the `occ config:app:set` equivalent), e.g. core's
// sharing policies. See internal/client/apps.go for the API behaviors.
package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ resource.Resource                   = &appConfigResource{}
	_ resource.ResourceWithConfigure      = &appConfigResource{}
	_ resource.ResourceWithImportState    = &appConfigResource{}
	_ resource.ResourceWithValidateConfig = &appConfigResource{}
	_ resource.ResourceWithModifyPlan     = &appConfigResource{}
)

type appConfigResource struct {
	client *client.Client
}

type appConfigModel struct {
	ID          types.String `tfsdk:"id"`
	AppID       types.String `tfsdk:"app_id"`
	Key         types.String `tfsdk:"key"`
	Value       types.String `tfsdk:"value"`
	StoredValue types.String `tfsdk:"stored_value"`
}

func NewAppConfigResource() resource.Resource {
	return &appConfigResource{}
}

func (r *appConfigResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_config"
}

func (r *appConfigResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Sets one app config value — the `occ config:app:set` equivalent — e.g. core's sharing policies (shareapi_*). Destroying it deletes the value, which restores the app's default. Creating it over a value that is already set takes that value over, with a warning at plan time: destroying the resource then restores the app's default, NOT the previous value. " +
			"Nextcloud doesn't validate app ids or keys: a typo is stored silently and does nothing. Values are not treated as sensitive. Requires an administrator account.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "\"<app_id>/<key>\" (the import id).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"app_id": schema.StringAttribute{
				Description: "App the value belongs to (\"core\" for server-wide settings).",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(appIDPattern, "must be an app id: lowercase letters, digits and underscores"),
				},
			},
			"key": schema.StringAttribute{
				Description: "Config key. installed_version, enabled and types (managed by Nextcloud itself) and core's public_* and remote_* keys are refused by the API.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"value": schema.StringAttribute{
				Description: "Value to set. Nextcloud may normalize it (e.g. a boolean key set to \"yes\" is stored as \"1\", see stored_value): that is not reported as a change, but a value changed outside Terraform is.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"stored_value": schema.StringAttribute{
				Description: "Value as Nextcloud stored it, read right after it was written.",
				Computed:    true,
			},
		},
	}
}

// ValidateConfig mirrors the API's own refusals (AppConfigController::
// verifyConfigKey on Nextcloud 35), so they fail at plan time.
func (r *appConfigResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg appConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.AppID.IsUnknown() || cfg.Key.IsUnknown() || cfg.AppID.IsNull() || cfg.Key.IsNull() {
		return
	}
	app, key := cfg.AppID.ValueString(), cfg.Key.ValueString()
	switch {
	case key == "installed_version" || key == "enabled" || key == "types":
		resp.Diagnostics.AddAttributeError(path.Root("key"), "Key managed by Nextcloud",
			fmt.Sprintf("%q is managed by Nextcloud itself and refused by the API. To enable or disable an app, use nextcloud_app.", key))
	case app == "core" && (strings.HasPrefix(key, "public_") || strings.HasPrefix(key, "remote_")):
		resp.Diagnostics.AddAttributeError(path.Root("key"), "Key refused by the API",
			"core's public_* and remote_* keys can't be set through the API.")
	case app == "core" && key == "encryption_enabled" && !cfg.Value.IsUnknown() && cfg.Value.ValueString() != "yes":
		resp.Diagnostics.AddAttributeError(path.Root("value"), "Encryption can't be disabled",
			"core/encryption_enabled can only be set to \"yes\" through the API.")
	}
}

func (r *appConfigResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// ModifyPlan warns when a create would take over a value set outside
// Terraform: it is overwritten, and a later destroy restores the app's
// default rather than that value.
func (r *appConfigResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// r.client is nil while the provider's configuration isn't known yet.
	if !req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var plan appConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.AppID.IsUnknown() || plan.Key.IsUnknown() {
		return
	}
	app, key := plan.AppID.ValueString(), plan.Key.ValueString()
	current, err := r.client.GetAppConfigValue(ctx, app, key)
	// Only a courtesy check: a real problem surfaces on apply.
	if err != nil || current == "" {
		return
	}
	// The value itself isn't shown: it may be a secret.
	resp.Diagnostics.AddAttributeWarning(path.Root("key"), "App config value already set",
		fmt.Sprintf("%[1]s already has a value in Nextcloud. Applying overwrites it, and destroying this resource later restores the app's default, not the current value. To review the current value first, import it: terraform import <address> %[1]s",
			appConfigID(app, key)))
}

func appConfigID(app, key string) string { return app + "/" + key }

func (r *appConfigResource) write(ctx context.Context, plan appConfigModel) (*appConfigModel, error) {
	app, key := plan.AppID.ValueString(), plan.Key.ValueString()
	if err := r.client.SetAppConfigValue(ctx, app, key, plan.Value.ValueString()); err != nil {
		return nil, err
	}
	stored, err := r.client.GetAppConfigValue(ctx, app, key)
	if err != nil {
		return nil, err
	}
	plan.ID = types.StringValue(appConfigID(app, key))
	plan.StoredValue = types.StringValue(stored)
	return &plan, nil
}

func (r *appConfigResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error setting app config value", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *appConfigResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appConfigModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	actual, err := r.client.GetAppConfigValue(ctx, state.AppID.ValueString(), state.Key.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading app config value", err.Error())
		return
	}
	// A key that isn't set reads as "": deleted outside Terraform (or, on
	// import, never set).
	if actual == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	// Unchanged since our write (possibly normalized): keep the configured
	// spelling. Changed by someone else (or imported): report the real value.
	if state.StoredValue.IsNull() || actual != state.StoredValue.ValueString() {
		state.Value = types.StringValue(actual)
		state.StoredValue = types.StringValue(actual)
	}
	state.ID = types.StringValue(appConfigID(state.AppID.ValueString(), state.Key.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *appConfigResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan appConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("Error setting app config value", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *appConfigResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state appConfigModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteAppConfigValue(ctx, state.AppID.ValueString(), state.Key.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting app config value", err.Error())
	}
}

// ImportState takes "<app_id>/<key>", split on the FIRST "/" (app ids
// can't contain one).
func (r *appConfigResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	app, key, ok := strings.Cut(req.ID, "/")
	if !ok || !appIDPattern.MatchString(app) || key == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected \"<app_id>/<key>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), app)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("key"), key)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
