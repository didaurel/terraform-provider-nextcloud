// user_resource.go - nextcloud_user resource
package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ resource.Resource                     = &userResource{}
	_ resource.ResourceWithConfigure        = &userResource{}
	_ resource.ResourceWithImportState      = &userResource{}
	_ resource.ResourceWithConfigValidators = &userResource{}
)

type userResource struct {
	client *client.Client
}

type userResourceModel struct {
	ID                types.String `tfsdk:"id"`
	UserID            types.String `tfsdk:"user_id"`
	DisplayName       types.String `tfsdk:"display_name"`
	Email             types.String `tfsdk:"email"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	Quota             QuotaValue   `tfsdk:"quota"`
	Enabled           types.Bool   `tfsdk:"enabled"`
	Language          types.String `tfsdk:"language"`
	Locale            types.String `tfsdk:"locale"`
	Timezone          types.String `tfsdk:"timezone"`
}

func NewUserResource() resource.Resource {
	return &userResource{}
}

func (r *userResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

// notClearableNote documents the one deliberate exception to "removing an
// Optional attribute reverts it to a default": confirmed empirically that
// Nextcloud rejects resetting these fields to "" (HTTP 400), so there is no
// value to revert to.
const notClearableNote = " Once set, it cannot be cleared through the Nextcloud API: removing the attribute from the configuration leaves the current value in place."

func (r *userResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Nextcloud user account. Requires an administrator account. Destroying the resource deletes the user AND all of their files. Group membership is managed separately with nextcloud_group_membership.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Same value as user_id.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"user_id": schema.StringAttribute{
				Description: "Login name, unique and immutable. Changing it forces a new user (the old one, and its files, are deleted).",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"display_name": schema.StringAttribute{
				Description: "Full name shown in the UI. Defaults to user_id.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					defaultsToAttribute{source: "user_id"},
				},
				// "" would be read back as the user id -> inconsistent result.
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"email": schema.StringAttribute{
				Description: "Primary email address. Nextcloud stores it in lowercase; a difference in case only is ignored. Removing it clears the address in Nextcloud. At least one of email or password_wo must be set: without a password, Nextcloud emails the user a link to set one (the account is created even if sending fails).",
				Optional:    true,
				Validators: []validator.String{
					// "" would be read back as null (confirmed) -> inconsistent result.
					stringvalidator.LengthAtLeast(1),
				},
			},
			"password_wo": schema.StringAttribute{
				Description: "Password, write-only: never stored in plan or state (requires Terraform/OpenTofu >= 1.11). It is only sent on creation and whenever password_wo_version changes. Must satisfy the instance's password policy.",
				Optional:    true,
				Sensitive:   true,
				WriteOnly:   true,
			},
			"password_wo_version": schema.Int64Attribute{
				Description: "Arbitrary number to bump to (re)apply password_wo — a write-only value can't trigger a change on its own.",
				Optional:    true,
			},
			"quota": schema.StringAttribute{
				CustomType:  QuotaType{},
				Description: `Storage quota: "none" (unlimited, the default) or a size such as "5 GB", "512MB" or a byte count (binary units: 1 GB = 1024^3 bytes). Equivalent spellings ("5 GB", "5GB", "5368709120") never cause a diff. Nextcloud rounds quotas to one decimal of the largest unit: "1500 MB" is applied as 1.5 GB (1536 MB). "default" is not supported.`,
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("none"),
				PlanModifiers: []planmodifier.String{
					quotaKeepEquivalentState{},
				},
				Validators: []validator.String{
					quotaValidator{},
				},
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the account can log in. Defaults to true.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"language": schema.StringAttribute{
				Description: "UI language code (e.g. \"fr\", \"de\"). Validated by Nextcloud." + notClearableNote,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"locale": schema.StringAttribute{
				Description: "Locale for dates and numbers (e.g. \"fr_FR\"). Validated by Nextcloud." + notClearableNote,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"timezone": schema.StringAttribute{
				Description: "IANA timezone (e.g. \"Europe/Paris\"). Validated by Nextcloud." + notClearableNote,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *userResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		// Confirmed: creating a user with neither -> HTTP 400 / OCS 108.
		resourcevalidator.AtLeastOneOf(path.MatchRoot("password_wo"), path.MatchRoot("email")),
		resourcevalidator.RequiredTogether(path.MatchRoot("password_wo"), path.MatchRoot("password_wo_version")),
	}
}

func (r *userResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	var password types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &password)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := plan.UserID.ValueString()
	createReq := client.CreateUserRequest{
		UserID:      id,
		Password:    password.ValueString(),
		Email:       plan.Email.ValueString(),
		DisplayName: plan.DisplayName.ValueString(),
		Quota:       plan.Quota.ValueString(),
	}
	if knownNonEmpty(plan.Language) {
		createReq.Language = plan.Language.ValueString()
	}

	if err := r.client.CreateUser(ctx, createReq); err != nil {
		detail := err.Error()
		if client.IsStatus(err, http.StatusBadRequest, 102) {
			detail = fmt.Sprintf("A user %q already exists. Import it instead: terraform import <address> %q\n\n%s", id, id, detail)
		}
		resp.Diagnostics.AddError("Error creating user", detail)
		return
	}

	// Record the user right away (only attributes known to be accurate), so
	// a failure in the follow-up calls below can't orphan an account that
	// already exists in Nextcloud — it gets recorded (tainted) instead.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Fields not confirmed to be accepted by POST /cloud/users.
	for key, v := range map[string]types.String{"locale": plan.Locale, "timezone": plan.Timezone} {
		if knownNonEmpty(v) {
			if err := r.client.SetUserField(ctx, id, key, v.ValueString()); err != nil {
				resp.Diagnostics.AddError("Error setting user "+key, err.Error())
				return
			}
		}
	}
	if !plan.Enabled.ValueBool() {
		if err := r.client.SetUserEnabled(ctx, id, false); err != nil {
			resp.Diagnostics.AddError("Error disabling user", err.Error())
			return
		}
	}

	r.readInto(ctx, id, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	u, err := r.client.GetUser(ctx, state.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading user", err.Error())
		return
	}
	if u == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	resp.Diagnostics.Append(userToModel(u, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := plan.UserID.ValueString()

	set := func(key, value string) bool {
		if err := r.client.SetUserField(ctx, id, key, value); err != nil {
			resp.Diagnostics.AddError("Error updating user "+key, err.Error())
			return false
		}
		return true
	}

	if !plan.DisplayName.Equal(state.DisplayName) && !set("displayname", plan.DisplayName.ValueString()) {
		return
	}
	// A null plan email clears it ("" is read back as null, confirmed).
	if !plan.Email.Equal(state.Email) && !set("email", plan.Email.ValueString()) {
		return
	}
	if equal, diags := plan.Quota.StringSemanticEquals(ctx, state.Quota); !diags.HasError() && !equal {
		if !set("quota", plan.Quota.ValueString()) {
			return
		}
	}
	for key, pair := range map[string][2]types.String{
		"language": {plan.Language, state.Language},
		"locale":   {plan.Locale, state.Locale},
		"timezone": {plan.Timezone, state.Timezone},
	} {
		if knownNonEmpty(pair[0]) && !pair[0].Equal(pair[1]) && !set(key, pair[0].ValueString()) {
			return
		}
	}
	if !plan.Enabled.Equal(state.Enabled) {
		if err := r.client.SetUserEnabled(ctx, id, plan.Enabled.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Error updating user enabled state", err.Error())
			return
		}
	}

	// Password last: if only the rotation fails, the other changes above are
	// already applied, so state keeps the OLD password_wo_version and the
	// next apply retries just the rotation.
	if !plan.PasswordWOVersion.Equal(state.PasswordWOVersion) {
		var password types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &password)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if !password.IsNull() {
			if err := r.client.SetUserField(ctx, id, "password", password.ValueString()); err != nil {
				resp.Diagnostics.AddError("Error changing user password", err.Error())
				plan.PasswordWOVersion = state.PasswordWOVersion
			}
		}
	}

	r.readInto(ctx, id, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteUser(ctx, state.UserID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting user", err.Error())
	}
}

// ImportState takes the user id as import ID. password_wo_version is left
// null: the provider can't know which password is set.
func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), req.ID)...)
}

// readInto refreshes m from the API after a write.
func (r *userResource) readInto(ctx context.Context, id string, m *userResourceModel, diags *diag.Diagnostics) {
	u, err := r.client.GetUser(ctx, id)
	if err != nil {
		diags.AddError("Error reading user", err.Error())
		return
	}
	if u == nil {
		diags.AddError("Error reading user", fmt.Sprintf("User %q could not be found right after being written.", id))
		return
	}
	diags.Append(userToModel(u, m)...)
}

// userToModel maps an API user onto the model. password_wo(_version) are
// left untouched: they never come from the API.
func userToModel(u *client.User, m *userResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.StringValue(u.ID)
	m.UserID = types.StringValue(u.ID)
	m.DisplayName = types.StringValue(u.DisplayName)
	if u.Email == nil || *u.Email == "" {
		m.Email = types.StringNull()
	} else if !sameEmail(m.Email.ValueString(), *u.Email) {
		// Otherwise keep the configured spelling: m holds the plan or the
		// prior state, and Nextcloud only ever returns lowercase.
		m.Email = types.StringValue(*u.Email)
	}
	m.Enabled = types.BoolValue(u.Enabled)
	m.Language = types.StringValue(u.Language)
	m.Locale = types.StringValue(u.Locale)
	m.Timezone = types.StringValue(u.Timezone)
	m.PasswordWO = types.StringNull()

	b, err := u.Quota.Bytes()
	if err != nil {
		diags.AddError("Error reading user quota", err.Error())
		return diags
	}
	m.Quota = NewQuotaValue(quotaFromBytes(b))
	return diags
}

// sameEmail compares two addresses the way Nextcloud stores them: trimmed
// and lowercased (User::setSystemEMailAddress).
func sameEmail(a, b string) bool {
	return strings.ToLower(strings.TrimSpace(a)) == strings.ToLower(strings.TrimSpace(b))
}

func knownNonEmpty(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}
