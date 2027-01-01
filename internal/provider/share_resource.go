// share_resource.go - nextcloud_share resource
//
// A user, group or public-link share of a file or folder OWNED BY THE
// PROVIDER'S ACCOUNT (its home, or an external storage mounted for it):
// the Share API always acts as the authenticated account. See
// internal/client/shares.go for the API behaviors this relies on.
package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ resource.Resource                     = &shareResource{}
	_ resource.ResourceWithConfigure        = &shareResource{}
	_ resource.ResourceWithImportState      = &shareResource{}
	_ resource.ResourceWithConfigValidators = &shareResource{}
	_ resource.ResourceWithValidateConfig   = &shareResource{}
)

const (
	shareTypeUser  = "user"
	shareTypeGroup = "group"
	shareTypeLink  = "link"
)

// Permission bits (OCP\Constants::PERMISSION_*) with a special role here.
const (
	permissionRead  = 1
	permissionShare = 16
)

var shareTypeCodes = map[string]int{
	shareTypeUser:  client.ShareTypeUser,
	shareTypeGroup: client.ShareTypeGroup,
	shareTypeLink:  client.ShareTypeLink,
}

func shareTypeName(code int) (string, bool) {
	for name, c := range shareTypeCodes {
		if c == code {
			return name, true
		}
	}
	return "", false
}

type shareResource struct {
	client *client.Client
}

type shareModel struct {
	ID                types.String `tfsdk:"id"`
	Path              types.String `tfsdk:"path"`
	ShareType         types.String `tfsdk:"share_type"`
	ShareWith         types.String `tfsdk:"share_with"`
	Permissions       types.Int64  `tfsdk:"permissions"`
	ExpireDate        types.String `tfsdk:"expire_date"`
	Note              types.String `tfsdk:"note"`
	Label             types.String `tfsdk:"label"`
	HideDownload      types.Bool   `tfsdk:"hide_download"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	Token             types.String `tfsdk:"token"`
	URL               types.String `tfsdk:"url"`
	Owner             types.String `tfsdk:"owner"`
}

func NewShareResource() resource.Resource {
	return &shareResource{}
}

func (r *shareResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_share"
}

func (r *shareResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{
			Description:   desc,
			Computed:      true,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Shares a file or folder with a user, a group, or through a public link. " +
			"The Share API always acts as the provider's account: the shared item must be visible to that account (its own files, or an external storage mounted for it with enable_sharing = true), and that account is the share's owner. " +
			"A share follows its file: if the item is renamed or moved outside Terraform, the next plan shows path drift and proposes a new share at the configured path.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("Share id (the import id)."),
			"path": schema.StringAttribute{
				Description: "Path of the shared item as the provider's account sees it, with a leading slash (e.g. \"/Projects/project-a\" for a sub-folder of an external storage mounted at /Projects).",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^/.*[^/]$`), `must start with "/" and not end with one`),
				},
			},
			"share_type": schema.StringAttribute{
				Description: "\"user\", \"group\" or \"link\" (public link). Changing it forces a new share.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.OneOf(shareTypeUser, shareTypeGroup, shareTypeLink),
				},
			},
			"share_with": schema.StringAttribute{
				Description: "Recipient user or group id. Required for user and group shares, not allowed for links. Can't be changed in place (the API refuses): changing it forces a new share.",
				Optional:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"permissions": schema.Int64Attribute{
				Description: "Sum of: 1 read, 2 update, 4 create, 8 delete, 16 share (e.g. 15 = everything but resharing). Unset = the server's default when the share is created (31 for user and group shares, 17 for links) — removing it later keeps the current value. User and group shares must include 1 (read). On a link that includes read, Nextcloud adds 16 by itself when public links may be added to other servers (its default): 1 and 17 are then the same, and no diff is shown. On a file, only read, update and share apply.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
				Validators: []validator.Int64{int64validator.Between(1, 31)},
			},
			"expire_date": schema.StringAttribute{
				Description: "Expiration date, \"YYYY-MM-DD\" (the share expires at the end of that day). Unset = whatever the server decides when the share is created, e.g. an enforced default expiration — removing it later keeps the current date.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`), `must be a date "YYYY-MM-DD"`),
				},
			},
			"note": schema.StringAttribute{
				Description: "Note shown to the recipient.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"label": schema.StringAttribute{
				Description: "Links only: label shown in the share list, to tell several links on the same item apart.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"hide_download": schema.BoolAttribute{
				Description: "Links only: hide the download button (view only). Defaults to false.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"password_wo": schema.StringAttribute{
				Description: "Links only: password protecting the link, write-only: never stored in plan or state, and never returned by Nextcloud (requires Terraform/OpenTofu >= 1.11). Subject to the server's password policy. Requires password_wo_version. Sent on creation and whenever password_wo_version changes.",
				Optional:    true,
				Sensitive:   true,
				WriteOnly:   true,
			},
			"password_wo_version": schema.Int64Attribute{
				Description: "Arbitrary number to bump to re-send password_wo (a write-only value can't trigger a change on its own).",
				Optional:    true,
			},
			"token": computedString("Links only: the link's token."),
			"url":   computedString("Links only: the public URL."),
			"owner": computedString("Account that owns the share (the provider's account)."),
		},
	}
}

func (r *shareResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		// Without a version, adding a password to an existing link would
		// plan "no changes" and silently leave the link unprotected.
		resourcevalidator.RequiredTogether(path.MatchRoot("password_wo"), path.MatchRoot("password_wo_version")),
	}
}

// ValidateConfig enforces which attributes go with which share type.
func (r *shareResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg shareModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.ShareType.IsUnknown() || cfg.ShareType.IsNull() {
		return
	}

	if cfg.ShareType.ValueString() == shareTypeLink {
		if !cfg.ShareWith.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root("share_with"), "share_with not allowed for links",
				"A public link has no recipient; remove share_with.")
		}
		return
	}

	if cfg.ShareWith.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("share_with"), "Missing share_with",
			fmt.Sprintf("A %s share needs share_with (the recipient %s id).", cfg.ShareType.ValueString(), cfg.ShareType.ValueString()))
	}
	// Confirmed: without read, a create silently adds it (4 -> 5) and every
	// later update is refused ("File share needs at least read permission").
	if p := cfg.Permissions; !p.IsNull() && !p.IsUnknown() && p.ValueInt64()&permissionRead == 0 {
		resp.Diagnostics.AddAttributeError(path.Root("permissions"), "Missing read permission",
			fmt.Sprintf("A %s share always includes read: use %d instead of %d.", cfg.ShareType.ValueString(), p.ValueInt64()|permissionRead, p.ValueInt64()))
	}
	for attr, set := range map[string]bool{
		"label":       !cfg.Label.IsNull(),
		"password_wo": !cfg.PasswordWO.IsNull(),
		"hide_download": !cfg.HideDownload.IsNull() && !cfg.HideDownload.IsUnknown() &&
			cfg.HideDownload.ValueBool(),
	} {
		if set {
			resp.Diagnostics.AddAttributeError(path.Root(attr), attr+" is for links only",
				fmt.Sprintf("%s only applies to share_type = \"link\".", attr))
		}
	}
}

func (r *shareResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// sharePermissions returns the permissions to record for s, given the
// planned or previously recorded ones. On a link with read, Nextcloud adds
// the share bit by itself (confirmed on create and update: 1 -> 17,
// 15 -> 31) unless federation on public shares is disabled; recording it
// would contradict the configuration, so the prior value is kept.
func sharePermissions(s *client.Share, prior types.Int64) types.Int64 {
	p := prior.ValueInt64() // 0 when null or unknown
	if s.ShareType == client.ShareTypeLink && p&permissionRead != 0 && s.Permissions == p|permissionShare {
		return prior
	}
	return types.Int64Value(s.Permissions)
}

// shareState converts an API share to the model. prior is the plan or the
// previous state: it supplies the password version (the write-only password
// itself is always null) and the permissions' configured form.
func shareState(s *client.Share, prior *shareModel) (*shareModel, error) {
	typeName, ok := shareTypeName(s.ShareType)
	if !ok {
		return nil, fmt.Errorf("share %s has type %d, which this provider doesn't manage (supported: user, group, link)", s.ID, s.ShareType)
	}
	m := &shareModel{
		ID:                types.StringValue(s.ID),
		Path:              types.StringValue(s.Path),
		ShareType:         types.StringValue(typeName),
		ShareWith:         types.StringNull(),
		Permissions:       sharePermissions(s, prior.Permissions),
		ExpireDate:        types.StringNull(),
		Note:              types.StringNull(),
		Label:             types.StringNull(),
		HideDownload:      types.BoolValue(bool(s.HideDownload)),
		PasswordWO:        types.StringNull(),
		PasswordWOVersion: prior.PasswordWOVersion,
		Token:             types.StringNull(),
		URL:               types.StringNull(),
		Owner:             types.StringValue(s.UIDOwner),
	}
	// "YYYY-MM-DD HH:MM:SS" -> "YYYY-MM-DD" (the API only takes a date).
	if len(s.Expiration) >= 10 {
		m.ExpireDate = types.StringValue(s.Expiration[:10])
	}
	if s.Note != "" {
		m.Note = types.StringValue(s.Note)
	}
	if typeName == shareTypeLink {
		// share_with reads back as "redacted" on a password-protected link.
		if s.Label != "" {
			m.Label = types.StringValue(s.Label)
		}
		if s.Token != "" {
			m.Token = types.StringValue(s.Token)
		}
		if s.URL != "" {
			m.URL = types.StringValue(s.URL)
		}
	} else {
		m.ShareWith = types.StringValue(s.ShareWith)
	}
	return m, nil
}

func boolParam(b bool) string {
	// The API's hideDownload parameter is a "true"/"false" string.
	if b {
		return "true"
	}
	return "false"
}

func (r *shareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config shareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	shareType := plan.ShareType.ValueString()
	code := shareTypeCodes[shareType]
	sharePath := plan.Path.ValueString()

	// Re-creating an existing user/group share silently returns the old one
	// with its old settings, so refuse instead of adopting it unawares.
	if shareType != shareTypeLink {
		existing, err := r.client.ListSharesForPath(ctx, sharePath)
		if err != nil {
			detail := err.Error()
			if client.IsNotFound(err) {
				detail = fmt.Sprintf("%q doesn't exist for the provider's account (%s): the path must be visible to the account the provider logs in as.\n\n%s", sharePath, r.client.Username, detail)
			}
			resp.Diagnostics.AddError("Error checking existing shares", detail)
			return
		}
		for _, s := range existing {
			if s.ShareType == code && s.ShareWith == plan.ShareWith.ValueString() {
				resp.Diagnostics.AddError("Share already exists",
					fmt.Sprintf("%q is already shared with %s %q (share id %s). Import it instead: terraform import <address> %s",
						sharePath, shareType, s.ShareWith, s.ID, s.ID))
				return
			}
		}
	}

	apiReq := client.CreateShareRequest{
		Path:       sharePath,
		ShareType:  code,
		ShareWith:  plan.ShareWith.ValueString(),
		Password:   config.PasswordWO.ValueString(),
		ExpireDate: plan.ExpireDate.ValueString(),
		Note:       plan.Note.ValueString(),
		Label:      plan.Label.ValueString(),
	}
	if !plan.Permissions.IsUnknown() && !plan.Permissions.IsNull() {
		apiReq.Permissions = plan.Permissions.ValueInt64()
	}

	s, err := r.client.CreateShare(ctx, apiReq)
	if err != nil {
		detail := err.Error()
		if client.IsNotFound(err) {
			detail = fmt.Sprintf("The path or the recipient doesn't exist (the path must be visible to the provider's account, %s).\n\n%s", r.client.Username, detail)
		}
		resp.Diagnostics.AddError("Error creating share", detail)
		return
	}
	// From here on the share exists: record it before anything else can
	// fail, so it isn't orphaned outside the state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), s.ID)...)

	if shareType == shareTypeLink && plan.HideDownload.ValueBool() {
		if s, err = r.client.UpdateShare(ctx, s.ID, map[string]any{"hideDownload": "true"}); err != nil {
			resp.Diagnostics.AddError("Error setting hide_download on the new link", err.Error())
			return
		}
	}

	r.setFromAPI(ctx, s.ID, &plan, &resp.State, &resp.Diagnostics)
}

// setFromAPI re-reads the share (the create/update responses don't carry
// every field the same way the GET does) and writes it to state.
func (r *shareResource) setFromAPI(ctx context.Context, id string, plan *shareModel, st *tfsdk.State, diags *diag.Diagnostics) {
	s, err := r.client.GetShare(ctx, id)
	if err != nil {
		diags.AddError("Error reading share", err.Error())
		return
	}
	if s == nil {
		diags.AddError("Error reading share", fmt.Sprintf("Share %s disappeared right after being written.", id))
		return
	}
	m, err := shareState(s, plan)
	if err != nil {
		diags.AddError("Unsupported share", err.Error())
		return
	}
	diags.Append(st.Set(ctx, m)...)
}

func (r *shareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state shareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	s, err := r.client.GetShare(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading share", err.Error())
		return
	}
	// Deleted outside Terraform — or with its recipient, or with the
	// external storage it lived on.
	if s == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	m, err := shareState(s, &state)
	if err != nil {
		resp.Diagnostics.AddError("Unsupported share", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *shareResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config shareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Everything updatable is sent every time (the API applies each
	// parameter it receives); path, type and recipient force a new share.
	params := map[string]any{
		"permissions": plan.Permissions.ValueInt64(),
		"expireDate":  plan.ExpireDate.ValueString(), // "" removes it
		"note":        plan.Note.ValueString(),
	}
	if plan.ShareType.ValueString() == shareTypeLink {
		params["label"] = plan.Label.ValueString()
		params["hideDownload"] = boolParam(plan.HideDownload.ValueBool())
		if !plan.PasswordWOVersion.Equal(state.PasswordWOVersion) {
			params["password"] = config.PasswordWO.ValueString() // "" removes it
		}
	}

	if _, err := r.client.UpdateShare(ctx, state.ID.ValueString(), params); err != nil {
		resp.Diagnostics.AddError("Error updating share", err.Error())
		return
	}
	r.setFromAPI(ctx, state.ID.ValueString(), &plan, &resp.State, &resp.Diagnostics)
}

func (r *shareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteShare(ctx, id.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting share", err.Error())
	}
}

// ImportState takes the share id (shown in the share's URL in the web UI,
// or listed by GET .../shares?path=...).
func (r *shareResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
