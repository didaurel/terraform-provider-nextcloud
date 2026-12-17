// user_oidc_user_resource.go - nextcloud_user_oidc_user resource
//
// Pre-provisions a user of a user_oidc provider before their first login,
// typically so admin rights (membership of a group excluded from the
// provider's group_whitelist_regex, e.g. "admin") can be granted up front.
package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ resource.Resource              = &userOIDCUserResource{}
	_ resource.ResourceWithConfigure = &userOIDCUserResource{}
)

type userOIDCUserResource struct {
	client *client.Client
}

type userOIDCUserModel struct {
	ID              types.String `tfsdk:"id"`
	ProviderID      types.Int64  `tfsdk:"provider_id"`
	UserID          types.String `tfsdk:"user_id"`
	NextcloudUserID types.String `tfsdk:"nextcloud_user_id"`
	RetainOnDestroy types.Bool   `tfsdk:"retain_on_destroy"`
}

func NewUserOIDCUserResource() resource.Resource {
	return &userOIDCUserResource{}
}

func (r *userOIDCUserResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_oidc_user"
}

func (r *userOIDCUserResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Pre-provisions a user of a user_oidc provider, exactly as their first login would, so they can be granted group memberships (e.g. \"admin\") before ever logging in. " +
			"Creation is idempotent: if the user already exists (e.g. they logged in before), it is ADOPTED as-is — so there is no import. " +
			"Display name, email, etc. are deliberately not managed: user_oidc overwrites them from the token's claims on every login. " +
			"Requires the user_oidc app and an administrator account.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Same value as nextcloud_user_id.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"provider_id": schema.Int64Attribute{
				Description: "provider_id of the nextcloud_user_oidc_provider the user belongs to.",
				Required:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
			},
			"user_id": schema.StringAttribute{
				Description: "The user's id as sent by the identity provider (the value of the provider's mapping_uid claim, or sub).",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"nextcloud_user_id": schema.StringAttribute{
				Description: "The user's actual Nextcloud id — reference THIS (not user_id) from nextcloud_group_membership. Equal to user_id when the provider's unique_uid is false; a sha256 hash when it is true (the default).",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"retain_on_destroy": schema.BoolAttribute{
				Description: "When true (the default), destroying this resource only removes it from Terraform state and leaves the Nextcloud account and its files in place — the account's lifecycle belongs to the identity provider, and it may have existed before Terraform adopted it. Set to false to really delete the account AND all of its files on destroy.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
		},
	}
}

func (r *userOIDCUserResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *userOIDCUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userOIDCUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	uid, err := r.client.CreateOIDCUser(ctx, plan.ProviderID.ValueInt64(), plan.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error provisioning OIDC user", err.Error())
		return
	}

	plan.ID = types.StringValue(uid)
	plan.NextcloudUserID = types.StringValue(uid)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *userOIDCUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userOIDCUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// user_oidc has no user GET; the Provisioning API sees these users too
	// (confirmed: listed under their real, possibly hashed, id).
	u, err := r.client.GetUser(ctx, state.NextcloudUserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading OIDC user", err.Error())
		return
	}
	if u == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update only ever changes retain_on_destroy (everything else is
// RequiresReplace or computed), which lives in state alone.
func (r *userOIDCUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan userOIDCUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *userOIDCUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userOIDCUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.RetainOnDestroy.ValueBool() {
		resp.Diagnostics.AddWarning("Nextcloud account retained",
			fmt.Sprintf("Removed from Terraform state only: the Nextcloud account %q and its files were kept (retain_on_destroy = true).", state.NextcloudUserID.ValueString()))
		return
	}

	// Only ever deletes a user_oidc account: the API refuses (404) for any
	// other backend, so a local account can't be deleted through this.
	if err := r.client.DeleteOIDCUser(ctx, state.NextcloudUserID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting OIDC user", err.Error())
	}
}
