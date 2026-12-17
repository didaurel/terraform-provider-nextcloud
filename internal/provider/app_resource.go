// app_resource.go - nextcloud_app resource
//
// Installs (from the app store) and enables an app, or makes sure it is
// disabled. See internal/client/apps.go for the API behaviors.
package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ resource.Resource                = &appResource{}
	_ resource.ResourceWithConfigure   = &appResource{}
	_ resource.ResourceWithImportState = &appResource{}
)

var appIDPattern = regexp.MustCompile(`^[a-z0-9_]+$`)

type appResource struct {
	client *client.Client
}

type appModel struct {
	ID                 types.String `tfsdk:"id"`
	AppID              types.String `tfsdk:"app_id"`
	Enabled            types.Bool   `tfsdk:"enabled"`
	DisableOnDestroy   types.Bool   `tfsdk:"disable_on_destroy"`
	Version            types.String `tfsdk:"version"`
	RestrictedToGroups types.List   `tfsdk:"restricted_to_groups"`
}

func NewAppResource() resource.Resource {
	return &appResource{}
}

func (r *appResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app"
}

func (r *appResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Makes sure an app is enabled — installing it from the app store first if needed — or disabled. " +
			"Enabling makes the app available to everyone; restricting it to groups isn't possible through the API (see restricted_to_groups). " +
			"There is no uninstall API: a disabled app's files stay on the server. Requires an administrator account.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Same value as app_id.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"app_id": schema.StringAttribute{
				Description: "App id, as in the app store URL or `occ app:list` (e.g. \"calendar\", \"user_oidc\").",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(appIDPattern, "must be an app id: lowercase letters, digits and underscores"),
				},
			},
			"enabled": schema.BoolAttribute{
				Description: "true (the default): install from the app store if needed, and enable. false: make sure the app is disabled (an app that isn't installed counts as disabled). Always-enabled core apps (e.g. files) can't be disabled.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"disable_on_destroy": schema.BoolAttribute{
				Description: "Disable the app when this resource is destroyed. Defaults to false: removing the resource only stops managing the app, so dropping e.g. user_oidc from the configuration can't cut single sign-on for the whole instance by accident.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"version": schema.StringAttribute{
				Description: "Installed version (null when the app isn't installed). Updating apps isn't managed here.",
				Computed:    true,
			},
			"restricted_to_groups": schema.ListAttribute{
				Description: "Groups the app is restricted to, when an administrator restricted it (web UI, or `occ app:enable --groups`); empty when it's enabled for everyone. Read-only: the API can't set it, and the provider never re-enables an already enabled app, so such a restriction is kept.",
				ElementType: types.StringType,
				Computed:    true,
			},
		},
	}
}

func (r *appResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// appState is the app's actual state on the server.
type appState struct {
	installed bool
	enabled   bool
	version   string
	groups    []string
}

func (r *appResource) readApp(ctx context.Context, id string) (*appState, error) {
	info, err := r.client.GetAppInfo(ctx, id)
	if err != nil {
		return nil, err
	}
	st := &appState{groups: []string{}}
	if info == nil {
		return st, nil
	}
	st.installed, st.version = true, info.Version
	if st.enabled, err = r.client.IsAppEnabled(ctx, id); err != nil {
		return nil, err
	}
	if st.enabled {
		// "yes" for everyone, a JSON list of group ids when restricted.
		v, err := r.client.GetAppConfigValue(ctx, id, "enabled")
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(v, "[") {
			if err := json.Unmarshal([]byte(v), &st.groups); err != nil {
				return nil, fmt.Errorf("unexpected group restriction %q for app %s: %w", v, id, err)
			}
		}
	}
	return st, nil
}

// converge enables or disables the app as wanted. It never re-enables an
// app that is already enabled, which would reset a group restriction.
func (r *appResource) converge(ctx context.Context, id string, want bool) diag.Diagnostics {
	var diags diag.Diagnostics
	st, err := r.readApp(ctx, id)
	if err != nil {
		diags.AddError("Error reading app", err.Error())
		return diags
	}
	switch {
	case want && !st.enabled:
		if err := r.client.EnableApp(ctx, id); err != nil {
			detail := err.Error()
			if client.IsNotFound(err) {
				detail = fmt.Sprintf("App %q is neither installed nor available in the app store (for this Nextcloud version).\n\n%s", id, detail)
			}
			diags.AddError("Error enabling app", detail)
		}
	case !want && st.enabled:
		if err := r.client.DisableApp(ctx, id); err != nil {
			detail := err.Error()
			if client.IsStatus(err, http.StatusInternalServerError, 0) {
				detail = fmt.Sprintf("App %q can't be disabled — most likely an always-enabled core app (e.g. files).\n\n%s", id, detail)
			}
			diags.AddError("Error disabling app", detail)
		}
	}
	return diags
}

func (r *appResource) setState(ctx context.Context, m appModel, st *appState) (appModel, diag.Diagnostics) {
	m.ID = m.AppID
	m.Enabled = types.BoolValue(st.enabled)
	m.Version = types.StringNull()
	if st.installed {
		m.Version = types.StringValue(st.version)
	}
	groups, diags := types.ListValueFrom(ctx, types.StringType, st.groups)
	m.RestrictedToGroups = groups
	return m, diags
}

func (r *appResource) apply(ctx context.Context, plan appModel, diags *diag.Diagnostics) *appModel {
	id := plan.AppID.ValueString()
	diags.Append(r.converge(ctx, id, plan.Enabled.ValueBool())...)
	if diags.HasError() {
		return nil
	}
	st, err := r.readApp(ctx, id)
	if err != nil {
		diags.AddError("Error reading app", err.Error())
		return nil
	}
	m, d := r.setState(ctx, plan, st)
	diags.Append(d...)
	return &m
}

func (r *appResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if m := r.apply(ctx, plan, &resp.Diagnostics); m != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
	}
}

func (r *appResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	st, err := r.readApp(ctx, state.AppID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading app", err.Error())
		return
	}
	// Removed from the server (its files deleted) while it was meant to be
	// enabled: the next plan reinstalls it.
	if !st.installed && state.Enabled.ValueBool() {
		resp.State.RemoveResource(ctx)
		return
	}
	m, diags := r.setState(ctx, state, st)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *appResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan appModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if m := r.apply(ctx, plan, &resp.Diagnostics); m != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
	}
}

func (r *appResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state appModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !state.DisableOnDestroy.ValueBool() {
		return
	}
	resp.Diagnostics.Append(r.converge(ctx, state.AppID.ValueString(), false)...)
}

func (r *appResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !appIDPattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected an app id, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("enabled"), true)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("disable_on_destroy"), false)...)
}
