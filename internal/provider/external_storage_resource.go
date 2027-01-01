// external_storage_resource.go - nextcloud_external_storage resource
//
// A global (admin-defined) mount of the files_external app, with one typed
// block per supported backend (s3, local) instead of a generic
// string map: booleans stay booleans, required parameters are enforced at
// plan time, and secrets are write-only attributes.
//
// API quirks this relies on (all confirmed on files_external 2.0.0, see
// internal/client/external_storages.go): updates must send the WHOLE
// object, mount options not sent keep their previous value (so all six are
// always sent), and "__unmodified__" keeps a stored secret.
package provider

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-nextcloud/internal/client"
)

var (
	_ resource.Resource                     = &externalStorageResource{}
	_ resource.ResourceWithConfigure        = &externalStorageResource{}
	_ resource.ResourceWithImportState      = &externalStorageResource{}
	_ resource.ResourceWithConfigValidators = &externalStorageResource{}
	_ resource.ResourceWithModifyPlan       = &externalStorageResource{}
)

// Backend and authentication mechanism ids, as listed by
// `occ files_external:backends storage|authentication`.
const (
	backendS3            = "amazons3"
	backendLocal         = "local"
	authNone             = "null::null"
	authS3AccessKey      = "amazons3::accesskey"
	defaultS3Timeout     = 15        // S3ConnectionTrait: $params['timeout'] ?? 15
	defaultS3PartSize    = 524288000 // S3ConnectionTrait: $params['uploadPartSize'] ?? 524288000
	minS3PartSize        = 5 * 1024 * 1024
	defaultMountPriority = 100
	checkChangesNever    = 0
	checkChangesAccess   = 1
)

type externalStorageResource struct {
	client *client.Client
}

type externalStorageModel struct {
	ID                    types.String       `tfsdk:"id"`
	StorageID             types.Int64        `tfsdk:"storage_id"`
	MountPoint            types.String       `tfsdk:"mount_point"`
	S3                    *s3StorageModel    `tfsdk:"s3"`
	Local                 *localStorageModel `tfsdk:"local"`
	ApplicableUsers       types.Set          `tfsdk:"applicable_users"`
	ApplicableGroups      types.Set          `tfsdk:"applicable_groups"`
	ReadOnly              types.Bool         `tfsdk:"read_only"`
	EnableSharing         types.Bool         `tfsdk:"enable_sharing"`
	Previews              types.Bool         `tfsdk:"previews"`
	Encrypt               types.Bool         `tfsdk:"encrypt"`
	CheckForChanges       types.Bool         `tfsdk:"check_for_changes"`
	EncodingCompatibility types.Bool         `tfsdk:"encoding_compatibility"`
}

type s3StorageModel struct {
	Bucket             types.String `tfsdk:"bucket"`
	Hostname           types.String `tfsdk:"hostname"`
	Port               types.Int64  `tfsdk:"port"`
	Region             types.String `tfsdk:"region"`
	StorageClass       types.String `tfsdk:"storage_class"`
	Proxy              types.String `tfsdk:"proxy"`
	UseSSL             types.Bool   `tfsdk:"use_ssl"`
	UsePathStyle       types.Bool   `tfsdk:"use_path_style"`
	LegacyAuth         types.Bool   `tfsdk:"legacy_auth"`
	UseMultipartCopy   types.Bool   `tfsdk:"use_multipart_copy"`
	UsePresignedURL    types.Bool   `tfsdk:"use_presigned_url"`
	Timeout            types.Int64  `tfsdk:"timeout"`
	UploadPartSize     types.Int64  `tfsdk:"upload_part_size"`
	AccessKey          types.String `tfsdk:"access_key"`
	SecretKeyWO        types.String `tfsdk:"secret_key_wo"`
	SecretKeyWOVersion types.Int64  `tfsdk:"secret_key_wo_version"`
	SSECKeyWO          types.String `tfsdk:"sse_c_key_wo"`
	SSECKeyWOVersion   types.Int64  `tfsdk:"sse_c_key_wo_version"`
}

type localStorageModel struct {
	Datadir types.String `tfsdk:"datadir"`
}

func NewExternalStorageResource() resource.Resource {
	return &externalStorageResource{}
}

func (r *externalStorageResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_external_storage"
}

// identityWarning is appended to the description of every parameter that
// is part of the storage's internal id.
const identityWarning = " Part of the storage's internal id: changing it on an existing mount makes Nextcloud see a NEW storage (re-scan, new file ids), which silently breaks every share inside the mount."

// replaceOnBackendSwitch forces a new storage when a backend block appears
// or disappears (i.e. the backend changes), rather than PUTting a different
// backend onto the same mount id.
func replaceOnBackendSwitch() planmodifier.Object {
	return objectplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.ObjectRequest, resp *objectplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = req.StateValue.IsNull() != req.PlanValue.IsNull()
		},
		"Switching to another backend creates a new storage.",
		"Switching to another backend creates a new storage.",
	)
}

func optionalString(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Description: desc,
		Optional:    true,
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

func boolWithDefault(desc string, def bool) schema.BoolAttribute {
	return schema.BoolAttribute{
		Description: fmt.Sprintf("%s Defaults to %t.", desc, def),
		Optional:    true,
		Computed:    true,
		Default:     booldefault.StaticBool(def),
	}
}

func secretVersion(secretAttr string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Description: fmt.Sprintf("Arbitrary number to bump to re-send %s (a write-only value can't trigger a change on its own).", secretAttr),
		Optional:    true,
	}
}

func (r *externalStorageResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a global (admin-defined) external storage mount of the files_external app. Exactly one backend block (s3 or local) must be set. (SMB is planned: it needs the smbclient PHP extension, absent from the official Nextcloud image.) " +
			"Nextcloud saves a storage even when it can't reach it: the provider then emits a warning with Nextcloud's status message rather than failing. " +
			"Deleting a storage also deletes every share inside it. Requires the files_external app and an administrator account.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Same value as storage_id, as a string.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"storage_id": schema.Int64Attribute{
				Description: "Numeric id of the mount (the import id). Nextcloud doesn't enforce unique mount points, so this is the only identity.",
				Computed:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"mount_point": schema.StringAttribute{
				Description: "Folder name the storage appears as, with a leading slash (e.g. \"/Projects\"). Can be changed in place.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^/.*[^/]$`), `must start with "/" and not end with one (e.g. "/Projects")`),
				},
			},
			"s3": schema.SingleNestedAttribute{
				Description:   "S3-compatible object storage (AWS S3, MinIO, Garage, Ceph...). Note that Nextcloud tries to CREATE the bucket if it doesn't exist.",
				Optional:      true,
				PlanModifiers: []planmodifier.Object{replaceOnBackendSwitch()},
				Attributes: map[string]schema.Attribute{
					"bucket": schema.StringAttribute{
						Description: "Bucket name." + identityWarning,
						Required:    true,
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"hostname": schema.StringAttribute{
						Description: "S3 endpoint host, without scheme (e.g. \"s3.eu-west-1.amazonaws.com\")." + identityWarning,
						Required:    true,
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"port": schema.Int64Attribute{
						Description: "Endpoint port. Unset = the scheme's default.",
						Optional:    true,
						Validators:  []validator.Int64{int64validator.Between(1, 65535)},
					},
					"region":        optionalString("Bucket region (e.g. \"eu-west-1\")."),
					"storage_class": optionalString("Storage class of uploaded objects (e.g. \"STANDARD_IA\"). Unset = the bucket's default."),
					"proxy":         optionalString("HTTP proxy URL for S3 requests."),
					"use_ssl":       boolWithDefault("Use HTTPS.", true),
					"use_path_style": boolWithDefault(
						"Path-style requests (https://host/bucket) instead of virtual-hosted style (https://bucket.host) — typically true for MinIO, false for AWS.", false),
					"legacy_auth":        boolWithDefault("Use the legacy v2 signature (very old S3 implementations).", false),
					"use_multipart_copy": boolWithDefault("Use multipart copy for large objects.", true),
					"use_presigned_url":  boolWithDefault("Serve downloads through presigned URLs.", false),
					"timeout": schema.Int64Attribute{
						Description: fmt.Sprintf("Request timeout in seconds. Not offered by the admin UI. Defaults to %d (Nextcloud's own default).", defaultS3Timeout),
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultS3Timeout),
						Validators:  []validator.Int64{int64validator.AtLeast(1)},
					},
					"upload_part_size": schema.Int64Attribute{
						Description: fmt.Sprintf("Multipart upload part size in bytes (min 5 MiB). Not offered by the admin UI; lowering it (e.g. to 104857600) helps multi-GB uploads that otherwise fail behind proxies. Defaults to %d (Nextcloud's own default).", defaultS3PartSize),
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultS3PartSize),
						Validators:  []validator.Int64{int64validator.AtLeast(minS3PartSize)},
					},
					"access_key": schema.StringAttribute{
						Description: "Static access key id. Leave unset to use the AWS SDK's default credential chain (environment, IRSA / EKS Pod Identity, instance profile) — with unset and with an empty key alike, Nextcloud falls back to that chain (confirmed in S3ConnectionTrait)." + identityWarning +
							" (Switching between unset and an empty key in an existing mount keeps the same id.)",
						Optional:   true,
						Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"secret_key_wo": schema.StringAttribute{
						Description: "Secret access key, write-only: never stored in plan or state, and never returned by Nextcloud (requires Terraform/OpenTofu >= 1.11). Required with access_key, along with secret_key_wo_version. Sent on creation and whenever access_key or secret_key_wo_version changes. Rotating the secret alone keeps every share; rotating access_key does not (see access_key).",
						Optional:    true,
						Sensitive:   true,
						WriteOnly:   true,
					},
					"secret_key_wo_version": secretVersion("secret_key_wo"),
					"sse_c_key_wo": schema.StringAttribute{
						Description: "Customer-provided server-side encryption key (SSE-C), write-only. Requires sse_c_key_wo_version. Sent on creation and whenever sse_c_key_wo_version changes.",
						Optional:    true,
						Sensitive:   true,
						WriteOnly:   true,
					},
					"sse_c_key_wo_version": secretVersion("sse_c_key_wo"),
				},
			},
			"local": schema.SingleNestedAttribute{
				Description:   "A directory of the Nextcloud server itself (e.g. an NFS export mounted into the pod). Nextcloud >= 28 only allows creating one when the system setting files_external_allow_create_new_local is true.",
				Optional:      true,
				PlanModifiers: []planmodifier.Object{replaceOnBackendSwitch()},
				Attributes: map[string]schema.Attribute{
					"datadir": schema.StringAttribute{
						Description: "Absolute path on the Nextcloud server, readable and writable by its web server user." + identityWarning,
						Required:    true,
						Validators:  []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`^/`), "must be an absolute path")},
					},
				},
			},
			"applicable_users": schema.SetAttribute{
				Description: "Users who see the mount. WARNING: when both applicable_users and applicable_groups are empty (the default), EVERY user sees it.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"applicable_groups": schema.SetAttribute{
				Description: "Groups whose members see the mount. WARNING: when both applicable_users and applicable_groups are empty (the default), EVERY user sees it.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"read_only":      boolWithDefault("Mount read-only.", false),
			"enable_sharing": boolWithDefault("Allow sharing files and folders of this mount. Turning it off doesn't delete existing shares, but no new share can be created (HTTP 403).", false),
			"previews":       boolWithDefault("Generate previews of the mount's files.", true),
			"encrypt":        boolWithDefault("Apply server-side encryption, when the encryption app is enabled.", true),
			"check_for_changes": boolWithDefault(
				"Check for changes made outside Nextcloud once on every direct access (true) or never (false; faster, for storages only Nextcloud writes to).", true),
			"encoding_compatibility": boolWithDefault("Compatibility with Mac NFD encoding (slow).", false),
		},
	}
}

func (r *externalStorageResource) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("s3"),
			path.MatchRoot("local"),
		),
		resourcevalidator.RequiredTogether(
			path.MatchRoot("s3").AtName("access_key"),
			path.MatchRoot("s3").AtName("secret_key_wo"),
			path.MatchRoot("s3").AtName("secret_key_wo_version"),
		),
		// Versions are mandatory: without one, adding or changing a secret
		// on an existing mount would plan "no changes" and silently never
		// send it.
		resourcevalidator.RequiredTogether(
			path.MatchRoot("s3").AtName("sse_c_key_wo"),
			path.MatchRoot("s3").AtName("sse_c_key_wo_version"),
		),
	}
}

func (r *externalStorageResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c, diags := clientFromProviderData(req.ProviderData, "Resource")
	resp.Diagnostics.Append(diags...)
	if c != nil {
		r.client = c
	}
}

// ModifyPlan warns when an in-place update would change the storage's
// internal id (see identityWarning) — the one change here that silently
// breaks things outside this resource.
func (r *externalStorageResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var state, plan externalStorageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var changed []string
	check := func(name string, before, after types.String) {
		if after.IsUnknown() {
			return
		}
		if before.ValueString() != after.ValueString() {
			changed = append(changed, name)
		}
	}
	switch {
	case state.S3 != nil && plan.S3 != nil:
		check("s3.bucket", state.S3.Bucket, plan.S3.Bucket)
		check("s3.hostname", state.S3.Hostname, plan.S3.Hostname)
		check("s3.access_key", state.S3.AccessKey, plan.S3.AccessKey)
	case state.Local != nil && plan.Local != nil:
		check("local.datadir", state.Local.Datadir, plan.Local.Datadir)
	}
	if len(changed) > 0 {
		resp.Diagnostics.AddWarning("External storage identity change",
			fmt.Sprintf("Changing %v on mount %s changes the storage's internal id: Nextcloud will see it as a NEW storage (full re-scan, new file ids), and every share inside this mount will stop working.",
				changed, state.MountPoint.ValueString()))
	}
}

// secretToSend decides what goes in a write-only secret's API field:
// the configured value when it must be (re)sent, "__unmodified__" to keep
// the stored one otherwise.
func secretToSend(mustSend bool, configured types.String) string {
	if mustSend {
		return configured.ValueString()
	}
	return client.UnmodifiedSecret
}

func versionChanged(prior, plan types.Int64) bool {
	return !prior.Equal(plan)
}

func setToStrings(ctx context.Context, s types.Set, diags *diag.Diagnostics) []string {
	out := []string{}
	if s.IsNull() || s.IsUnknown() {
		return out
	}
	diags.Append(s.ElementsAs(ctx, &out, false)...)
	return out
}

// storageRequest builds the full API body. config supplies the write-only
// values; prior is the current state (nil on create) and decides whether
// each secret must be sent.
func storageRequest(ctx context.Context, plan, config, prior *externalStorageModel) (client.ExternalStorageRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	checkChanges := checkChangesNever
	if plan.CheckForChanges.ValueBool() {
		checkChanges = checkChangesAccess
	}
	req := client.ExternalStorageRequest{
		MountPoint: plan.MountPoint.ValueString(),
		MountOptions: map[string]any{
			"readonly":                 plan.ReadOnly.ValueBool(),
			"enable_sharing":           plan.EnableSharing.ValueBool(),
			"previews":                 plan.Previews.ValueBool(),
			"encrypt":                  plan.Encrypt.ValueBool(),
			"filesystem_check_changes": checkChanges,
			"encoding_compatibility":   plan.EncodingCompatibility.ValueBool(),
		},
		ApplicableUsers:  setToStrings(ctx, plan.ApplicableUsers, &diags),
		ApplicableGroups: setToStrings(ctx, plan.ApplicableGroups, &diags),
		// Not exposed: confirmed that an update ignores it, so it could only
		// ever be set at creation. Always the API default.
		Priority: defaultMountPriority,
	}

	switch {
	case plan.S3 != nil:
		p, c := plan.S3, config.S3
		port := ""
		if !p.Port.IsNull() {
			port = strconv.FormatInt(p.Port.ValueInt64(), 10)
		}
		opts := map[string]any{
			"bucket":            p.Bucket.ValueString(),
			"hostname":          p.Hostname.ValueString(),
			"port":              port,
			"region":            p.Region.ValueString(),
			"storageClass":      p.StorageClass.ValueString(),
			"proxy":             p.Proxy.ValueString(),
			"use_ssl":           p.UseSSL.ValueBool(),
			"use_path_style":    p.UsePathStyle.ValueBool(),
			"legacy_auth":       p.LegacyAuth.ValueBool(),
			"useMultipartCopy":  p.UseMultipartCopy.ValueBool(),
			"use_presigned_url": p.UsePresignedURL.ValueBool(),
			// Stored and read back as strings, like `occ files_external:config`.
			"timeout":        strconv.FormatInt(p.Timeout.ValueInt64(), 10),
			"uploadPartSize": strconv.FormatInt(p.UploadPartSize.ValueInt64(), 10),
		}
		var priorS3 *s3StorageModel
		if prior != nil {
			priorS3 = prior.S3
		}
		opts["sse_c_key"] = secretToSend(
			priorS3 == nil || versionChanged(priorS3.SSECKeyWOVersion, p.SSECKeyWOVersion),
			c.SSECKeyWO)

		if p.AccessKey.IsNull() {
			req.AuthMechanism = authNone
		} else {
			req.AuthMechanism = authS3AccessKey
			opts["key"] = p.AccessKey.ValueString()
			// A secret belongs to its access key: keeping the stored one
			// with a new key would break the mount. This also covers the
			// switch from the default credential chain (prior key null),
			// where nothing is stored yet.
			opts["secret"] = secretToSend(
				priorS3 == nil || !priorS3.AccessKey.Equal(p.AccessKey) || versionChanged(priorS3.SecretKeyWOVersion, p.SecretKeyWOVersion),
				c.SecretKeyWO)
		}
		req.Backend, req.BackendOptions = backendS3, opts

	case plan.Local != nil:
		req.Backend, req.AuthMechanism = backendLocal, authNone
		req.BackendOptions = map[string]any{"datadir": plan.Local.Datadir.ValueString()}

	default:
		diags.AddError("No backend block", "Exactly one of s3 or local must be set; this is a provider bug if validation let it through.")
	}
	return req, diags
}

// Typed readers for backendOptions/mountOptions values, which come back
// JSON-typed as sent (bool, string, number).

func optStr(m map[string]any, key string) string {
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func optStrOrNull(m map[string]any, key string) types.String {
	if s := optStr(m, key); s != "" {
		return types.StringValue(s)
	}
	return types.StringNull()
}

func optBool(m map[string]any, key string, def bool, diags *diag.Diagnostics) types.Bool {
	raw, ok := m[key]
	if !ok || raw == nil {
		return types.BoolValue(def)
	}
	b, ok := settingBool(raw)
	if !ok {
		diags.AddError("Unexpected external storage option", fmt.Sprintf("Option %q: expected a boolean, got %v (%T).", key, raw, raw))
	}
	return types.BoolValue(b)
}

// optInt reads a number stored either as a JSON number or a numeric string;
// "" or missing gives def (null when def is nil).
func optInt(m map[string]any, key string, def *int64, diags *diag.Diagnostics) types.Int64 {
	fallback := types.Int64Null()
	if def != nil {
		fallback = types.Int64Value(*def)
	}
	switch v := m[key].(type) {
	case nil:
		return fallback
	case float64:
		if v == math.Trunc(v) {
			return types.Int64Value(int64(v))
		}
	case string:
		if v == "" {
			return fallback
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return types.Int64Value(n)
		}
	}
	diags.AddError("Unexpected external storage option", fmt.Sprintf("Option %q: expected an integer, got %v (%T).", key, m[key], m[key]))
	return fallback
}

func int64Ptr(v int64) *int64 { return &v }

// storageModel converts an API object to the resource model. Write-only
// attributes are always null; their _version attributes are carried over
// from versionsFrom (plan or prior state), since the API knows nothing
// about them.
func storageModel(ctx context.Context, s *client.ExternalStorage, versionsFrom *externalStorageModel) (*externalStorageModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := &externalStorageModel{
		ID:         types.StringValue(strconv.FormatInt(s.ID, 10)),
		StorageID:  types.Int64Value(s.ID),
		MountPoint: types.StringValue(s.MountPoint),
	}

	users, d := types.SetValueFrom(ctx, types.StringType, nonNil(s.ApplicableUsers))
	diags.Append(d...)
	groups, d := types.SetValueFrom(ctx, types.StringType, nonNil(s.ApplicableGroups))
	diags.Append(d...)
	m.ApplicableUsers, m.ApplicableGroups = users, groups

	mo := s.MountOptions
	m.ReadOnly = optBool(mo, "readonly", false, &diags)
	m.EnableSharing = optBool(mo, "enable_sharing", false, &diags)
	m.Previews = optBool(mo, "previews", true, &diags)
	m.Encrypt = optBool(mo, "encrypt", true, &diags)
	m.CheckForChanges = optBool(mo, "filesystem_check_changes", true, &diags)
	m.EncodingCompatibility = optBool(mo, "encoding_compatibility", false, &diags)

	bo := s.BackendOptions
	switch {
	case s.Backend == backendS3 && (s.AuthMechanism == authNone || s.AuthMechanism == authS3AccessKey):
		s3 := &s3StorageModel{
			Bucket:             types.StringValue(optStr(bo, "bucket")),
			Hostname:           types.StringValue(optStr(bo, "hostname")),
			Port:               optInt(bo, "port", nil, &diags),
			Region:             optStrOrNull(bo, "region"),
			StorageClass:       optStrOrNull(bo, "storageClass"),
			Proxy:              optStrOrNull(bo, "proxy"),
			UseSSL:             optBool(bo, "use_ssl", true, &diags),
			UsePathStyle:       optBool(bo, "use_path_style", false, &diags),
			LegacyAuth:         optBool(bo, "legacy_auth", false, &diags),
			UseMultipartCopy:   optBool(bo, "useMultipartCopy", true, &diags),
			UsePresignedURL:    optBool(bo, "use_presigned_url", false, &diags),
			Timeout:            optInt(bo, "timeout", int64Ptr(defaultS3Timeout), &diags),
			UploadPartSize:     optInt(bo, "uploadPartSize", int64Ptr(defaultS3PartSize), &diags),
			AccessKey:          types.StringNull(),
			SecretKeyWO:        types.StringNull(),
			SecretKeyWOVersion: types.Int64Null(),
			SSECKeyWO:          types.StringNull(),
			SSECKeyWOVersion:   types.Int64Null(),
		}
		// An empty key (static-credentials mode with nothing set, as some
		// occ-based setups do for IRSA) behaves exactly like no key.
		if s.AuthMechanism == authS3AccessKey {
			s3.AccessKey = optStrOrNull(bo, "key")
		}
		if versionsFrom != nil && versionsFrom.S3 != nil {
			s3.SecretKeyWOVersion = versionsFrom.S3.SecretKeyWOVersion
			s3.SSECKeyWOVersion = versionsFrom.S3.SSECKeyWOVersion
		}
		m.S3 = s3

	case s.Backend == backendLocal:
		m.Local = &localStorageModel{Datadir: types.StringValue(optStr(bo, "datadir"))}

	default:
		diags.AddError("Unsupported external storage",
			fmt.Sprintf("Storage %d uses backend %q with authentication %q, which this provider doesn't manage yet (supported: amazons3 with static or default-chain credentials, local).",
				s.ID, s.Backend, s.AuthMechanism))
	}
	return m, diags
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// warnIfUnavailable surfaces Nextcloud's own availability check: the
// storage is saved either way, so this is a warning, not an error.
func warnIfUnavailable(s *client.ExternalStorage, diags *diag.Diagnostics) {
	if s.Status != 0 {
		diags.AddWarning("External storage saved but not available",
			fmt.Sprintf("Nextcloud saved mount %s (id %d) but can't use it right now (status %d): %s",
				s.MountPoint, s.ID, s.Status, s.StatusMessage))
	}
}

func (r *externalStorageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config externalStorageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiReq, diags := storageRequest(ctx, &plan, &config, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	s, err := r.client.CreateExternalStorage(ctx, apiReq)
	if err != nil {
		resp.Diagnostics.AddError("Error creating external storage", err.Error())
		return
	}
	warnIfUnavailable(s, &resp.Diagnostics)

	m, diags := storageModel(ctx, s, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		// Keep track of what was created so it isn't orphaned.
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("storage_id"), s.ID)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strconv.FormatInt(s.ID, 10))...)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *externalStorageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state externalStorageModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	s, err := r.client.GetExternalStorage(ctx, state.StorageID.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error reading external storage", err.Error())
		return
	}
	if s == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	m, diags := storageModel(ctx, s, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *externalStorageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config, state externalStorageModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	apiReq, diags := storageRequest(ctx, &plan, &config, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	s, err := r.client.UpdateExternalStorage(ctx, state.StorageID.ValueInt64(), apiReq)
	if err != nil {
		resp.Diagnostics.AddError("Error updating external storage", err.Error())
		return
	}
	warnIfUnavailable(s, &resp.Diagnostics)

	m, diags := storageModel(ctx, s, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *externalStorageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("storage_id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteExternalStorage(ctx, id.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Error deleting external storage", err.Error())
	}
}

// ImportState takes the numeric storage id (`occ files_external:list`
// shows it as "Mount ID").
func (r *externalStorageResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil || id <= 0 {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected the numeric storage id (\"Mount ID\" in `occ files_external:list`), got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("storage_id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
