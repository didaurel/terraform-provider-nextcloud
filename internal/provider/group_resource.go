// group_resource.go - nextcloud_group resource
package provider

import (
	"context"
	"fmt"
	"net/http"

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
	_ resource.Resource                = &groupResource{}
	_ resource.ResourceWithConfigure   = &groupResource{}
	_ resource.ResourceWithImportState = &groupResource{}
)

type groupResource struct {
	client *client.Client
}

type groupResourceModel struct {
	ID          types.String `tfsdk:"id"`
	GroupID     types.String `tfsdk:"group_id"`
	DisplayName types.String `tfsdk:"display_name"`
}

func NewGroupResource() resource.Resource {
	return &groupResource{}
}

func (r *groupResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (r *groupResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Nextcloud group. Requires an administrator account.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Same value as group_id.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"group_id": schema.StringAttribute{
				Description: "Unique, immutable identifier of the group (may contain spaces and non-ASCII characters). Changing it forces a new group to be created.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"display_name": schema.StringAttribute{
				Description: "Name shown in the Nextcloud UI. Can be changed in place. Defaults to group_id, which is also what Nextcloud itself uses when no display name is given.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					defaultsToAttribute{source: "group_id"},
				},
				// "" would be read back as the group id -> inconsistent result.
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *groupResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

func (r *groupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := plan.GroupID.ValueString()
	if err := r.client.CreateGroup(ctx, id, plan.DisplayName.ValueString()); err != nil {
		detail := err.Error()
		if client.IsStatus(err, http.StatusBadRequest, 102) {
			detail = fmt.Sprintf("A group %q already exists. Import it instead: terraform import <address> %q\n\n%s", id, id, detail)
		}
		resp.Diagnostics.AddError("Error creating group", detail)
		return
	}

	// Saved before the follow-up read so a failing read can't orphan a group
	// that already exists in Nextcloud (it gets recorded, tainted).
	plan.ID = types.StringValue(id)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.GetGroup(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading group after creation", err.Error())
		return
	}
	if group == nil {
		resp.Diagnostics.AddError("Error reading group after creation", fmt.Sprintf("Group %q was created but could not be found right after.", id))
		return
	}

	plan.DisplayName = types.StringValue(group.DisplayName)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *groupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	group, err := r.client.GetGroup(ctx, state.GroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading group", err.Error())
		return
	}
	if group == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state.ID = types.StringValue(group.ID)
	state.GroupID = types.StringValue(group.ID)
	state.DisplayName = types.StringValue(group.DisplayName)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *groupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state groupResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// group_id is RequiresReplace, so display_name is the only thing an
	// in-place update can change.
	if !plan.DisplayName.Equal(state.DisplayName) {
		if err := r.client.SetGroupDisplayName(ctx, plan.GroupID.ValueString(), plan.DisplayName.ValueString()); err != nil {
			resp.Diagnostics.AddError("Error updating group", err.Error())
			return
		}
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *groupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteGroup(ctx, state.GroupID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting group", err.Error())
	}
}

// ImportState takes the group id as import ID.
func (r *groupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("group_id"), req.ID)...)
}
