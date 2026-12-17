// group_membership_resource.go - nextcloud_group_membership resource
//
// One resource per (group, user) pair, NON-authoritative: members added
// outside Terraform (by hand, or auto-provisioned by an SSO backend) are
// left alone. This maps directly onto the API, whose add/remove calls are
// idempotent (confirmed: repeating either answers HTTP 200).
package provider

import (
	"context"
	"fmt"
	"net/http"
	"slices"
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
	_ resource.Resource                = &groupMembershipResource{}
	_ resource.ResourceWithConfigure   = &groupMembershipResource{}
	_ resource.ResourceWithImportState = &groupMembershipResource{}
)

type groupMembershipResource struct {
	client *client.Client
}

type groupMembershipResourceModel struct {
	ID      types.String `tfsdk:"id"`
	GroupID types.String `tfsdk:"group_id"`
	UserID  types.String `tfsdk:"user_id"`
}

func NewGroupMembershipResource() resource.Resource {
	return &groupMembershipResource{}
}

func (r *groupMembershipResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group_membership"
}

func (r *groupMembershipResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Makes a user a member of a group. One resource per (group, user) pair; non-authoritative: other members of the group, including ones added outside Terraform or by SSO auto-provisioning, are left untouched. Requires an administrator account. " +
			"With user_oidc group provisioning, only use this on groups NOT matching the provider's group_whitelist_regex (e.g. \"admin\"): on every login, user_oidc removes the user from any matching group absent from their token, so Terraform and the identity provider would keep undoing each other.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "\"<group_id>/<user_id>\".",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"group_id": schema.StringAttribute{
				Description: "Id of the group.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"user_id": schema.StringAttribute{
				Description: "Id of the user.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					// A user id can't contain "/" (confirmed: creating "a/b"
					// -> HTTP 400 / OCS 101 "Only the following characters
					// are allowed in a Login: a-z, A-Z, 0-9, spaces and
					// _.@-'"), which is what makes the "<group_id>/<user_id>"
					// import id unambiguous.
					noSlashValidator{},
				},
			},
		},
	}
}

func (r *groupMembershipResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *groupMembershipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupMembershipResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groupID, userID := plan.GroupID.ValueString(), plan.UserID.ValueString()

	if err := r.client.AddUserToGroup(ctx, userID, groupID); err != nil {
		// Both codes come with an empty message (confirmed), so spell out
		// what they mean on THIS endpoint.
		detail := err.Error()
		switch {
		case client.IsStatus(err, http.StatusBadRequest, 102):
			detail = fmt.Sprintf("Group %q does not exist.\n\n%s", groupID, detail)
		case client.IsStatus(err, http.StatusBadRequest, 103):
			detail = fmt.Sprintf("User %q does not exist.\n\n%s", userID, detail)
		}
		resp.Diagnostics.AddError("Error adding user to group", detail)
		return
	}

	plan.ID = types.StringValue(membershipID(groupID, userID))
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *groupMembershipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	members, found, err := r.client.GetGroupMembers(ctx, state.GroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading group members", err.Error())
		return
	}
	// Group deleted, or user removed from it (or deleted) outside
	// Terraform: the membership is gone, the next plan re-creates it.
	if !found || !slices.Contains(members, state.UserID.ValueString()) {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(membershipID(state.GroupID.ValueString(), state.UserID.ValueString()))
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is never called: every attribute is RequiresReplace (or computed).
func (r *groupMembershipResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected update", "nextcloud_group_membership has no updatable attribute; this is a provider bug.")
}

func (r *groupMembershipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupMembershipResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groupID, userID := state.GroupID.ValueString(), state.UserID.ValueString()

	err := r.client.RemoveUserFromGroup(ctx, userID, groupID)
	if err == nil {
		return
	}
	// The response for a missing GROUP on this endpoint hasn't been
	// observed, so instead of guessing its code, check directly: if the
	// group is gone, so is the membership.
	if g, getErr := r.client.GetGroup(ctx, groupID); getErr == nil && g == nil {
		return
	}
	resp.Diagnostics.AddError("Error removing user from group", err.Error())
}

// ImportState takes "<group_id>/<user_id>", split on the LAST "/" since a
// user id can't contain one but a group id might.
func (r *groupMembershipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	groupID, userID, ok := parseMembershipID(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected \"<group_id>/<user_id>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group_id"), groupID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), userID)...)
}

func membershipID(groupID, userID string) string {
	return groupID + "/" + userID
}

func parseMembershipID(id string) (groupID, userID string, ok bool) {
	i := strings.LastIndex(id, "/")
	if i <= 0 || i == len(id)-1 {
		return "", "", false
	}
	return id[:i], id[i+1:], true
}

// noSlashValidator rejects a "/" anywhere in the value.
type noSlashValidator struct{}

func (v noSlashValidator) Description(ctx context.Context) string {
	return `must not contain "/"`
}

func (v noSlashValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v noSlashValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.Contains(req.ConfigValue.ValueString(), "/") {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid user id", `A Nextcloud user id can't contain "/".`)
	}
}
