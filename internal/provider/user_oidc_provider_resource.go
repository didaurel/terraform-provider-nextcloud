// user_oidc_provider_resource.go - nextcloud_user_oidc_provider resource
//
// An OpenID Connect provider of the user_oidc app (Keycloak, Entra ID,
// Authentik...). Requires the user_oidc app to be installed and enabled.
package provider

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ resource.Resource                = &userOIDCProviderResource{}
	_ resource.ResourceWithConfigure   = &userOIDCProviderResource{}
	_ resource.ResourceWithImportState = &userOIDCProviderResource{}
	_ resource.ResourceWithModifyPlan  = &userOIDCProviderResource{}
)

const defaultOIDCScope = "openid email profile"

// oidcSetting describes one entry of the provider's "settings" object. The
// key list and every default come from the API itself (GET
// .../supported-settings and the object returned by a fresh create on
// user_oidc 8.13.0): all strings default to "", all booleans to false
// except uniqueUid (true). Attribute names follow the matching `occ
// user_oidc:provider` option where one exists (e.g. --mapping-uid ->
// mapping_uid, --entraid-group-names -> entraid_group_names), so they read
// familiarly to anyone who configured user_oidc from the command line.
type oidcSetting struct {
	attr    string
	key     string
	isBool  bool
	defBool bool
	desc    string
}

var oidcSettings = []oidcSetting{
	// Attribute mappings (claim names).
	{attr: "mapping_uid", key: "mappingUid", desc: "Claim used as the user id (e.g. \"preferred_username\"). Empty = the sub claim. Changing it once users have logged in gives them new, empty accounts (see the plan-time warning)."},
	{attr: "mapping_display_name", key: "mappingDisplayName", desc: "Claim used as the display name."},
	{attr: "mapping_email", key: "mappingEmail", desc: "Claim used as the email address."},
	{attr: "mapping_quota", key: "mappingQuota", desc: "Claim used as the storage quota."},
	{attr: "mapping_groups", key: "mappingGroups", desc: "Claim holding the user's groups (used by group_provisioning)."},
	{attr: "mapping_group_admin_for", key: "mappingGroupAdminFor", desc: "Claim listing the groups the user is a group admin (subadmin) of. When set, user_oidc REMOVES on every login any subadmin right not present in the token, regardless of group_whitelist_regex."},
	{attr: "mapping_language", key: "mappingLanguage", desc: "Claim used as the account language."},
	{attr: "mapping_locale", key: "mappingLocale", desc: "Claim used as the account locale."},
	{attr: "mapping_address", key: "mappingAddress", desc: "Claim used as the address."},
	{attr: "mapping_street_address", key: "mappingStreetaddress", desc: "Claim used as the street address."},
	{attr: "mapping_postal_code", key: "mappingPostalcode", desc: "Claim used as the postal code."},
	{attr: "mapping_locality", key: "mappingLocality", desc: "Claim used as the locality."},
	{attr: "mapping_region", key: "mappingRegion", desc: "Claim used as the region."},
	{attr: "mapping_country", key: "mappingCountry", desc: "Claim used as the country."},
	{attr: "mapping_website", key: "mappingWebsite", desc: "Claim used as the website."},
	{attr: "mapping_avatar", key: "mappingAvatar", desc: "Claim used as the avatar."},
	{attr: "mapping_twitter", key: "mappingTwitter", desc: "Claim used as the Twitter handle."},
	{attr: "mapping_fediverse", key: "mappingFediverse", desc: "Claim used as the fediverse handle."},
	{attr: "mapping_organisation", key: "mappingOrganisation", desc: "Claim used as the organisation."},
	{attr: "mapping_role", key: "mappingRole", desc: "Claim used as the role."},
	{attr: "mapping_headline", key: "mappingHeadline", desc: "Claim used as the headline."},
	{attr: "mapping_biography", key: "mappingBiography", desc: "Claim used as the biography."},
	{attr: "mapping_phone", key: "mappingPhonenumber", desc: "Claim used as the phone number."},
	{attr: "mapping_gender", key: "mappingGender", desc: "Claim used as the gender."},
	{attr: "mapping_pronouns", key: "mappingPronouns", desc: "Claim used as the pronouns."},
	{attr: "mapping_birthdate", key: "mappingBirthdate", desc: "Claim used as the birth date."},
	{attr: "extra_claims", key: "extraClaims", desc: "Extra claims to request when getting tokens."},

	// Behavior.
	{attr: "unique_uid", key: "uniqueUid", isBool: true, defBool: true, desc: "Hash the user id (sha256) instead of using the claim value as-is. Defaults to true, like the API. Set to false (with mapping_uid) for predictable, readable user ids — required to reference users by their claim value."},
	{attr: "provider_based_id", key: "providerBasedId", isBool: true, desc: "Derive the user id from the provider as well."},
	{attr: "check_bearer", key: "checkBearer", isBool: true, desc: "Check Bearer tokens of API/WebDAV calls against this provider."},
	{attr: "bearer_provisioning", key: "bearerProvisioning", isBool: true, desc: "Auto-provision users on API/WebDAV calls carrying a Bearer token."},
	{attr: "use_private_key_jwt", key: "usePrivateKeyJwt", isBool: true, desc: "Authenticate with a private key JWT instead of the client secret."},
	{attr: "send_id_token_hint", key: "sendIdTokenHint", isBool: true, desc: "Send the ID token as a hint to the end session endpoint on logout."},
	{attr: "enrich_login_id_token_with_userinfo", key: "enrichLoginIdTokenWithUserinfo", isBool: true, desc: "Merge the userinfo endpoint's claims into the login ID token."},
	{attr: "resolve_nested_claims", key: "nestedAndFallbackClaims", isBool: true, desc: "Support dot-separated and fallback claim mappings (e.g. \"a.b | c\")."},

	// Group provisioning.
	{attr: "group_provisioning", key: "groupProvisioning", isBool: true, desc: "Create and sync the user's groups from mapping_groups on every login. Groups absent from the token are removed, EXCEPT those not matching group_whitelist_regex."},
	{attr: "group_whitelist_regex", key: "groupWhitelistRegex", desc: "PHP regex (with delimiters, e.g. \"/^(?!(?:admin)$).+$/\") limiting which groups group_provisioning manages. Groups NOT matching it are never added nor removed by the sync — so they can safely be managed by Terraform (nextcloud_group_membership), e.g. \"admin\"."},
	{attr: "group_restrict_login_to_whitelist", key: "restrictLoginToGroups", isBool: true, desc: "Refuse login to users in none of the whitelisted groups."},
	{attr: "group_forbid_login_without_group", key: "forbidLoginWithoutGroup", isBool: true, desc: "Refuse login to users with no group in the groups claim."},
	{attr: "entraid_group_names", key: "azureGroupNames", isBool: true, desc: "Resolve Entra ID group GUIDs to names through Microsoft Graph."},
}

type userOIDCProviderResource struct {
	client *client.Client
}

func NewUserOIDCProviderResource() resource.Resource {
	return &userOIDCProviderResource{}
}

func (r *userOIDCProviderResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_oidc_provider"
}

func (r *userOIDCProviderResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Description: "Same value as provider_id, as a string.",
			Computed:    true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"provider_id": schema.Int64Attribute{
			Description: "Numeric id assigned by user_oidc (used by nextcloud_user_oidc_user).",
			Computed:    true,
			PlanModifiers: []planmodifier.Int64{
				int64planmodifier.UseStateForUnknown(),
			},
		},
		"identifier": schema.StringAttribute{
			Description: "Unique name of the provider, shown on the login button. Can't be renamed: changing it forces a new provider (delete + create). Deleting a provider does NOT delete the accounts provisioned through it (confirmed), but with unique_uid = true their ids are derived hashes, so avoid renaming a provider that users already log in through.",
			Required:    true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplace(),
			},
			Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"client_id": schema.StringAttribute{
			Description: "OAuth2 client id registered at the identity provider.",
			Required:    true,
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"client_secret_wo": schema.StringAttribute{
			Description: "OAuth2 client secret, write-only: never stored in plan or state, and never returned by Nextcloud (requires Terraform/OpenTofu >= 1.11). Sent on creation and whenever client_secret_wo_version changes.",
			Required:    true,
			Sensitive:   true,
			WriteOnly:   true,
		},
		"client_secret_wo_version": schema.Int64Attribute{
			Description: "Arbitrary number to bump to re-send client_secret_wo (a write-only value can't trigger a change on its own).",
			Optional:    true,
		},
		"discovery_endpoint": schema.StringAttribute{
			Description: "OpenID discovery document URL. Nextcloud fetches and validates it on every create/update, so it must be reachable FROM the Nextcloud server (an identity provider on a private IP also needs the allow_local_remote_servers system setting).",
			Required:    true,
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"end_session_endpoint": schema.StringAttribute{
			Description: "End session endpoint, to also log the user out of the identity provider.",
			Optional:    true,
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"post_logout_uri": schema.StringAttribute{
			Description: "URI the identity provider redirects to after logout.",
			Optional:    true,
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		},
		"scope": schema.StringAttribute{
			Description: "Requested scopes. Defaults to \"" + defaultOIDCScope + "\" (add e.g. \"groups\" for group_provisioning).",
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(defaultOIDCScope),
		},
	}
	for _, s := range oidcSettings {
		if s.isBool {
			attrs[s.attr] = schema.BoolAttribute{
				Description: fmt.Sprintf("%s Defaults to %t.", s.desc, s.defBool),
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(s.defBool),
			}
		} else {
			attrs[s.attr] = schema.StringAttribute{
				Description: s.desc + " Defaults to \"\" (unset).",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
			}
		}
	}

	resp.Schema = schema.Schema{
		Description: "Manages an OpenID Connect provider of the user_oidc app (Keycloak, Entra ID, Authentik...). Requires the user_oidc app and an administrator account.",
		Attributes:  attrs,
	}
}

func (r *userOIDCProviderResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// ModifyPlan warns when a change affects which Nextcloud account a login
// reaches. Read in user_oidc 8.13.0 (UserMapper::getOrCreate and
// LocalIdService::getId): an account is first looked up by provider and
// mapping_uid claim VALUE, and only when that fails by the id derived from
// unique_uid / provider_based_id. So a new claim loses existing accounts,
// while the other two only change the ids of accounts not seen before.
func (r *userOIDCProviderResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var before, after oidcIdentity
	resp.Diagnostics.Append(before.read(ctx, req.State)...)
	resp.Diagnostics.Append(after.read(ctx, req.Plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !after.claim.IsUnknown() && before.claimName() != after.claimName() {
		resp.Diagnostics.AddAttributeWarning(path.Root("mapping_uid"), "User identity claim change",
			fmt.Sprintf("Users will be identified by the %q claim instead of %q. Anyone whose two claims differ gets a new, empty account at their next login, or reaches another user's account if its id matches. Their current account and files are kept, but they no longer log in to it.",
				after.claimName(), before.claimName()))
	}
	if after.uniqueUID.IsUnknown() || after.providerBasedID.IsUnknown() {
		return
	}
	if before.idForm() != after.idForm() {
		resp.Diagnostics.AddAttributeWarning(path.Root("unique_uid"), "User id format change",
			fmt.Sprintf("Ids of new users will be %s instead of %s. user_oidc 8.13 keeps the accounts it already knows; older versions, and accounts that have not logged in since user_oidc started recording their claim, get a new, empty account instead.",
				after.idForm(), before.idForm()))
	}
}

// oidcIdentity holds the settings that decide a user's account.
type oidcIdentity struct {
	claim                      types.String
	uniqueUID, providerBasedID types.Bool
}

func (i *oidcIdentity) read(ctx context.Context, src attrReader) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(src.GetAttribute(ctx, path.Root("mapping_uid"), &i.claim)...)
	diags.Append(src.GetAttribute(ctx, path.Root("unique_uid"), &i.uniqueUID)...)
	diags.Append(src.GetAttribute(ctx, path.Root("provider_based_id"), &i.providerBasedID)...)
	return diags
}

func (i oidcIdentity) claimName() string {
	if c := i.claim.ValueString(); c != "" {
		return c
	}
	return "sub"
}

// idForm describes the derived id; unique_uid wins over provider_based_id.
func (i oidcIdentity) idForm() string {
	switch {
	case i.uniqueUID.ValueBool():
		return "a hash"
	case i.providerBasedID.ValueBool():
		return "the claim prefixed with the provider's identifier"
	default:
		return "the claim value as-is"
	}
}

// attrReader is implemented by tfsdk.Plan, tfsdk.State and tfsdk.Config.
type attrReader interface {
	GetAttribute(ctx context.Context, p path.Path, target interface{}) diag.Diagnostics
}

// oidcProviderRequest builds the API body from a plan, settings included.
func oidcProviderRequest(ctx context.Context, src attrReader) (client.OIDCProviderRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var identifier, clientID, discovery, endSession, postLogout, scope types.String
	diags.Append(src.GetAttribute(ctx, path.Root("identifier"), &identifier)...)
	diags.Append(src.GetAttribute(ctx, path.Root("client_id"), &clientID)...)
	diags.Append(src.GetAttribute(ctx, path.Root("discovery_endpoint"), &discovery)...)
	diags.Append(src.GetAttribute(ctx, path.Root("end_session_endpoint"), &endSession)...)
	diags.Append(src.GetAttribute(ctx, path.Root("post_logout_uri"), &postLogout)...)
	diags.Append(src.GetAttribute(ctx, path.Root("scope"), &scope)...)

	req := client.OIDCProviderRequest{
		Identifier:         identifier.ValueString(),
		ClientID:           clientID.ValueString(),
		DiscoveryEndpoint:  discovery.ValueString(),
		EndSessionEndpoint: stringPtrOrNil(endSession),
		PostLogoutURI:      stringPtrOrNil(postLogout),
		Scope:              scope.ValueString(),
		Settings:           make(map[string]any, len(oidcSettings)),
	}
	for _, s := range oidcSettings {
		if s.isBool {
			var v types.Bool
			diags.Append(src.GetAttribute(ctx, path.Root(s.attr), &v)...)
			req.Settings[s.key] = v.ValueBool()
		} else {
			var v types.String
			diags.Append(src.GetAttribute(ctx, path.Root(s.attr), &v)...)
			req.Settings[s.key] = v.ValueString()
		}
	}
	return req, diags
}

// setOIDCProviderState writes every attribute from the API object.
// client_secret_wo is always null (write-only); its version comes from the
// caller since the API knows nothing about it.
func setOIDCProviderState(ctx context.Context, st *tfsdk.State, p *client.OIDCProvider, secretVersion types.Int64) diag.Diagnostics {
	var diags diag.Diagnostics
	set := func(attr string, v any) {
		diags.Append(st.SetAttribute(ctx, path.Root(attr), v)...)
	}

	set("id", strconv.FormatInt(p.ID, 10))
	set("provider_id", p.ID)
	set("identifier", p.Identifier)
	set("client_id", p.ClientID)
	set("client_secret_wo", types.StringNull())
	set("client_secret_wo_version", secretVersion)
	set("discovery_endpoint", p.DiscoveryEndpoint)
	set("end_session_endpoint", nullIfEmpty(p.EndSessionEndpoint))
	set("post_logout_uri", nullIfEmpty(p.PostLogoutURI))
	set("scope", p.Scope)

	for _, s := range oidcSettings {
		raw, present := p.Settings[s.key]
		if s.isBool {
			v := s.defBool
			if present {
				b, ok := settingBool(raw)
				if !ok {
					diags.AddError("Unexpected user_oidc setting value", fmt.Sprintf("Setting %q: expected a boolean, got %v (%T).", s.key, raw, raw))
					continue
				}
				v = b
			}
			set(s.attr, v)
		} else {
			v := ""
			if present && raw != nil {
				str, ok := raw.(string)
				if !ok {
					diags.AddError("Unexpected user_oidc setting value", fmt.Sprintf("Setting %q: expected a string, got %v (%T).", s.key, raw, raw))
					continue
				}
				v = str
			}
			set(s.attr, v)
		}
	}
	return diags
}

func (r *userOIDCProviderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	apiReq, diags := oidcProviderRequest(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	var secret types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_secret_wo"), &secret)...)
	var version types.Int64
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("client_secret_wo_version"), &version)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s := secret.ValueString()
	apiReq.ClientSecret = &s

	p, err := r.client.CreateOIDCProvider(ctx, apiReq)
	if err != nil {
		detail := err.Error()
		if client.IsStatus(err, http.StatusConflict, 0) {
			detail = fmt.Sprintf("A provider %q already exists. Import it instead: terraform import <address> %q\n\n%s", apiReq.Identifier, apiReq.Identifier, detail)
		}
		resp.Diagnostics.AddError("Error creating OIDC provider", detail)
		return
	}

	resp.Diagnostics.Append(setOIDCProviderState(ctx, &resp.State, p, version)...)
}

func (r *userOIDCProviderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var id, version types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("provider_id"), &id)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("client_secret_wo_version"), &version)...)
	if resp.Diagnostics.HasError() {
		return
	}

	p, err := r.client.GetOIDCProvider(ctx, id.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error reading OIDC provider", err.Error())
		return
	}
	if p == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(setOIDCProviderState(ctx, &resp.State, p, version)...)
}

func (r *userOIDCProviderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	apiReq, diags := oidcProviderRequest(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	var id, planVersion, stateVersion types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("provider_id"), &id)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("client_secret_wo_version"), &planVersion)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("client_secret_wo_version"), &stateVersion)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only re-send the secret when its version changed; nil leaves the
	// stored one untouched (clientSecret is optional on update).
	if !planVersion.Equal(stateVersion) {
		var secret types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("client_secret_wo"), &secret)...)
		if resp.Diagnostics.HasError() {
			return
		}
		s := secret.ValueString()
		apiReq.ClientSecret = &s
	}

	if err := r.client.UpdateOIDCProvider(ctx, id.ValueInt64(), apiReq); err != nil {
		resp.Diagnostics.AddError("Error updating OIDC provider", err.Error())
		return
	}

	p, err := r.client.GetOIDCProvider(ctx, id.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error reading OIDC provider after update", err.Error())
		return
	}
	if p == nil {
		resp.Diagnostics.AddError("Error reading OIDC provider after update", fmt.Sprintf("Provider %d disappeared right after being updated.", id.ValueInt64()))
		return
	}
	resp.Diagnostics.Append(setOIDCProviderState(ctx, &resp.State, p, planVersion)...)
}

func (r *userOIDCProviderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("provider_id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteOIDCProvider(ctx, id.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Error deleting OIDC provider", err.Error())
	}
}

// ImportState takes the provider's identifier (the name admins know), not
// its numeric id.
func (r *userOIDCProviderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	p, err := r.client.GetOIDCProviderByIdentifier(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Error importing OIDC provider", err.Error())
		return
	}
	if p == nil {
		resp.Diagnostics.AddError("OIDC provider not found", fmt.Sprintf("No user_oidc provider with identifier %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("provider_id"), p.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.FormatInt(p.ID, 10))...)
}

// settingBool accepts the JSON boolean observed on user_oidc 8.13.0 and,
// defensively, the "1"/"0" strings or numbers PHP apps sometimes return.
func settingBool(raw any) (bool, bool) {
	switch v := raw.(type) {
	case bool:
		return v, true
	case float64:
		return v != 0, true
	case string:
		switch v {
		case "1", "true":
			return true, true
		case "0", "false", "":
			return false, true
		}
	}
	return false, false
}

func stringPtrOrNil(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func nullIfEmpty(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}
