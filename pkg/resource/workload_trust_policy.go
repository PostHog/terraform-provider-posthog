package resource

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	"github.com/posthog/terraform-provider/pkg/resource/core"
)

const (
	workloadTrustPolicyCreateSummary = "Workload trust policies can't be created with Terraform"
	workloadTrustPolicyCreateDetail  = "PostHog only lets an organization admin or owner create a workload trust policy, in the PostHog app. " +
		"Create it there, then import it with an `import` block or `terraform import`. " +
		"If Terraform managed this policy before, it no longer exists in PostHog: remove the resource from your configuration or import its replacement."

	workloadTrustPolicyUpdateSummary = "Workload trust policies can't be changed with Terraform"
	workloadTrustPolicyUpdateDetail  = "PostHog only lets an organization admin or owner change a workload trust policy, in the PostHog app. " +
		"Change the policy there, or change your configuration to match it."

	workloadTrustPolicyDeleteDetail = "workload trust policies can't be deleted with Terraform, and this one can still mint tokens. " +
		"To revoke it, delete it in the PostHog app and run Terraform again. " +
		"To keep the policy and stop managing it, use a `removed` block with `destroy = false`, or `terraform state rm`"
)

func NewWorkloadTrustPolicy() resource.Resource {
	return core.NewGenericResource[WorkloadTrustPolicyResourceTFModel, struct{}, httpclient.WorkloadTrustPolicy](
		WorkloadTrustPolicyOps{},
		core.ProjectScopedImportParser[WorkloadTrustPolicyResourceTFModel](),
	)
}

type WorkloadTrustPolicyResourceTFModel struct {
	core.BaseStringIdentifiable
	core.BaseProjectID
	Name             types.String `tfsdk:"name"`
	Issuer           types.String `tfsdk:"issuer"`
	ProviderName     types.String `tfsdk:"workload_provider"`
	Subject          types.String `tfsdk:"subject"`
	SubjectName      types.String `tfsdk:"subject_name"`
	Conditions       types.Map    `tfsdk:"conditions"`
	Scopes           types.Set    `tfsdk:"scopes"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	ServiceAccountID types.String `tfsdk:"service_account_id"`
	CreatedAt        types.String `tfsdk:"created_at"`
	UpdatedAt        types.String `tfsdk:"updated_at"`
}

// WorkloadTrustPolicyOps implements an import-only resource: PostHog refuses
// every token on writes, so the create, update and delete operations fail
// without sending a request.
type WorkloadTrustPolicyOps struct{}

func (o WorkloadTrustPolicyOps) ResourceName() string {
	return "workload_trust_policy"
}

func (o WorkloadTrustPolicyOps) Schema() schema.Schema {
	requiredString := func(maxLength int, description string) schema.StringAttribute {
		return schema.StringAttribute{
			Required:            true,
			MarkdownDescription: description,
			Validators: []validator.String{
				stringvalidator.LengthBetween(1, maxLength),
			},
		}
	}

	return schema.Schema{
		MarkdownDescription: "Track a PostHog Trusted Workload policy, which lets a workload such as a CI job exchange its OIDC token for a PostHog token.\n\n" +
			"**This resource is import-only.** PostHog only lets an organization admin or owner create, change or delete a policy, in the PostHog app. " +
			"Import an existing policy, and `terraform plan` shows when it no longer matches your configuration. " +
			"Applying a create, change or delete fails and leaves the policy as it is.\n\n" +
			"Reading a policy needs a personal API key with the `workload_trust_policy:read` scope, owned by an organization admin or owner.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "UUID of the policy.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": core.ProjectIDSchemaAttribute(),
			"name":       requiredString(200, "Name that says what the policy is for."),
			"issuer":     requiredString(255, "OIDC issuer of the workload, such as `https://token.actions.githubusercontent.com` for GitHub Actions."),
			// "provider" is a reserved attribute name in Terraform.
			"workload_provider": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Workload provider that PostHog recorded for the issuer, such as `github_actions`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"subject":      requiredString(255, "The workload's immutable ID, such as a GitHub repository ID."),
			"subject_name": requiredString(255, "The workload's name, such as `owner/repo`."),
			"conditions": schema.MapAttribute{
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default:     mapdefault.StaticValue(types.MapValueMust(types.StringType, map[string]attr.Value{})),
				MarkdownDescription: "Claims a token must carry, as claim name to exact value, such as a branch or an environment. " +
					"Leaving this out means the policy has no conditions.",
				Validators: []validator.Map{
					conditionValuesValidator{},
				},
			},
			"scopes": schema.SetAttribute{
				Required:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Scopes that every token minted under this policy carries.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
				},
			},
			"service_account_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "UUID of the service account that tokens from this policy act as. " +
					"Set it to see a change of service account in the plan, or leave it out to ignore it.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"enabled": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the policy can mint tokens. Defaults to `true`.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the policy was created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Timestamp when the policy was last changed.",
			},
		},
	}
}

// conditionValuesValidator checks that each condition value has 1 to 200
// characters. PostHog drops empty values, so one would never plan clean.
type conditionValuesValidator struct{}

func (v conditionValuesValidator) Description(_ context.Context) string {
	return "each value must have 1 to 200 characters"
}

func (v conditionValuesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v conditionValuesValidator) ValidateMap(ctx context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	for claim, element := range req.ConfigValue.Elements() {
		value, ok := element.(types.String)
		if !ok || value.IsUnknown() {
			continue
		}
		if length := utf8.RuneCountInString(value.ValueString()); length < 1 || length > 200 {
			resp.Diagnostics.AddAttributeError(req.Path.AtMapKey(claim), "Invalid condition value",
				fmt.Sprintf("Condition %q: %s, got %d.", claim, v.Description(ctx), length))
		}
	}
}

// ModifyResourcePlan rejects a create at plan time. An update only warns, so the
// plan still shows how the policy differs from the configuration. A resource
// being imported has state when this runs, so it is not taken for a create.
func (o WorkloadTrustPolicyOps) ModifyResourcePlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	switch {
	case req.Plan.Raw.IsNull():
		resp.Diagnostics.AddWarning("Workload trust policies can't be deleted with Terraform",
			"Applying this destroy fails: "+workloadTrustPolicyDeleteDetail+".")
	case req.State.Raw.IsNull():
		resp.Diagnostics.AddError(workloadTrustPolicyCreateSummary, workloadTrustPolicyCreateDetail)
	case !resp.Plan.Raw.Equal(req.State.Raw):
		resp.Diagnostics.AddWarning(workloadTrustPolicyUpdateSummary, workloadTrustPolicyUpdateDetail)
	}
}

func (o WorkloadTrustPolicyOps) BuildCreateRequest(_ context.Context, _ WorkloadTrustPolicyResourceTFModel) (struct{}, diag.Diagnostics) {
	var diags diag.Diagnostics
	diags.AddError(workloadTrustPolicyCreateSummary, workloadTrustPolicyCreateDetail)
	return struct{}{}, diags
}

func (o WorkloadTrustPolicyOps) BuildUpdateRequest(_ context.Context, _, _ WorkloadTrustPolicyResourceTFModel) (struct{}, diag.Diagnostics) {
	var diags diag.Diagnostics
	diags.AddError(workloadTrustPolicyUpdateSummary, workloadTrustPolicyUpdateDetail)
	return struct{}{}, diags
}

func (o WorkloadTrustPolicyOps) MapResponseToModel(ctx context.Context, resp httpclient.WorkloadTrustPolicy, model *WorkloadTrustPolicyResourceTFModel) diag.Diagnostics {
	var diags, d diag.Diagnostics

	model.ID = types.StringValue(resp.ID)
	model.Name = types.StringValue(resp.Name)
	model.Issuer = types.StringValue(resp.Issuer)
	model.ProviderName = types.StringPointerValue(resp.Provider)
	model.Subject = types.StringValue(resp.Subject)
	model.SubjectName = types.StringValue(resp.SubjectName)
	model.Enabled = types.BoolValue(resp.Enabled)
	model.CreatedAt = types.StringPointerValue(resp.CreatedAt)
	model.UpdatedAt = types.StringPointerValue(resp.UpdatedAt)

	model.ServiceAccountID = types.StringNull()
	if resp.ServiceAccount != nil {
		model.ServiceAccountID = types.StringValue(resp.ServiceAccount.ID)
	}

	conditions := resp.Conditions
	if conditions == nil {
		conditions = map[string]string{}
	}
	model.Conditions, d = types.MapValueFrom(ctx, types.StringType, conditions)
	diags.Append(d...)

	model.Scopes, d = types.SetValueFrom(ctx, types.StringType, resp.Scopes)
	diags.Append(d...)

	return diags
}

func (o WorkloadTrustPolicyOps) Create(_ context.Context, _ httpclient.PosthogClient, _ WorkloadTrustPolicyResourceTFModel, _ struct{}) (httpclient.WorkloadTrustPolicy, error) {
	return httpclient.WorkloadTrustPolicy{}, errors.New("workload trust policies are import-only")
}

func (o WorkloadTrustPolicyOps) Read(ctx context.Context, client httpclient.PosthogClient, model WorkloadTrustPolicyResourceTFModel) (httpclient.WorkloadTrustPolicy, httpclient.HTTPStatusCode, error) {
	return client.GetWorkloadTrustPolicy(ctx, model.GetEffectiveProjectID(), model.GetID())
}

func (o WorkloadTrustPolicyOps) Update(_ context.Context, _ httpclient.PosthogClient, _ WorkloadTrustPolicyResourceTFModel, _ struct{}) (httpclient.WorkloadTrustPolicy, httpclient.HTTPStatusCode, error) {
	return httpclient.WorkloadTrustPolicy{}, 0, errors.New("workload trust policies are import-only")
}

// Delete fails rather than dropping the policy from state, which would leave a
// standing credential in place while looking like it was revoked.
func (o WorkloadTrustPolicyOps) Delete(_ context.Context, _ httpclient.PosthogClient, _ WorkloadTrustPolicyResourceTFModel) (httpclient.HTTPStatusCode, error) {
	return 0, errors.New(workloadTrustPolicyDeleteDetail)
}
