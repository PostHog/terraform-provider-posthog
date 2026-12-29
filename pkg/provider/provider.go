package provider

import (
	"context"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	posthogdata "github.com/posthog/terraform-provider/pkg/data"
	posthogdatasource "github.com/posthog/terraform-provider/pkg/datasource"
	"github.com/posthog/terraform-provider/pkg/httpclient"
	posthogresource "github.com/posthog/terraform-provider/pkg/resource"
	posthogcore "github.com/posthog/terraform-provider/pkg/resource/core"
)

const (
	EnvPostHogAPIKey         = "POSTHOG_API_KEY"
	EnvPostHogHost           = "POSTHOG_HOST"
	EnvPostHogProjectId      = "POSTHOG_PROJECT_ID"
	EnvPostHogOrganizationId = "POSTHOG_ORGANIZATION_ID"
)

var (
	_ provider.Provider                       = &PostHogProvider{}
	_ provider.ProviderWithFunctions          = &PostHogProvider{}
	_ provider.ProviderWithEphemeralResources = &PostHogProvider{}
)

type PostHogProviderModel struct {
	Host           types.String `tfsdk:"host"`
	APIKey         types.String `tfsdk:"api_key"`
	ProjectID      types.String `tfsdk:"project_id"`
	OrganizationID types.String `tfsdk:"organization_id"`
}

type PostHogProvider struct {
	version string
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &PostHogProvider{
			version: version,
		}
	}
}

func (p *PostHogProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "posthog"
	resp.Version = p.version
}

func (p *PostHogProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"host": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: fmt.Sprintf(
					"Base URL for the PostHog API. Defaults to `https://us.posthog.com`. Can be set via `%s`", EnvPostHogHost,
				),
			},
			"api_key": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: fmt.Sprintf(
					"API key of a PostHog [service account](https://posthog.com/docs/api/service-accounts). Can be set via `%s` environment variable.", EnvPostHogAPIKey,
				),
			},
			"project_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: fmt.Sprintf(
					"Default project ID (environment) to target. Can be set via `%s` environment variable.", EnvPostHogProjectId,
				),
			},
			"organization_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: fmt.Sprintf(
					"Default organization to target. Accepts an organization UUID or slug; slugs are resolved to a UUID for API calls. `@current` is not accepted. Can be set via `%s` environment variable.", EnvPostHogOrganizationId,
				),
				Validators: []validator.String{posthogcore.NotCurrentOrganizationAlias{}},
			},
		},
	}
}

func (p *PostHogProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data PostHogProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	host := "https://us.posthog.com"
	if !data.Host.IsNull() {
		host = data.Host.ValueString()
	} else if envHost := os.Getenv(EnvPostHogHost); envHost != "" {
		host = envHost
	}

	apiKey := os.Getenv(EnvPostHogAPIKey)
	if !data.APIKey.IsNull() {
		apiKey = data.APIKey.ValueString()
	}
	if apiKey == "" {
		resp.Diagnostics.AddError("Missing API key",
			fmt.Sprintf("The provider requires a PostHog API key. Create one for a service account, then set it in configuration or as env var: %s.", EnvPostHogAPIKey))
		return
	}

	projectID := os.Getenv(EnvPostHogProjectId)
	if !data.ProjectID.IsNull() {
		projectID = data.ProjectID.ValueString()
	}

	organizationID := os.Getenv(EnvPostHogOrganizationId)
	if !data.OrganizationID.IsNull() {
		organizationID = data.OrganizationID.ValueString()
	}
	if organizationID == httpclient.CurrentOrganizationAlias {
		resp.Diagnostics.AddError("Unsupported organization_id", httpclient.ErrCurrentOrganizationAlias.Error()+
			`. Resources whose state still holds "@current" are looked up in the provider's organization_id until the next apply records it.`)
		return
	}

	tflog.Debug(ctx, "configured PostHog provider", map[string]any{"host": host})

	providerData := posthogdata.ProviderData{
		Client:                httpclient.NewDefaultClient(host, apiKey, p.version),
		DefaultProjectID:      projectID,
		DefaultOrganizationID: organizationID,
	}
	resp.DataSourceData = providerData
	resp.ResourceData = providerData
}

func (p *PostHogProvider) Resources(_ context.Context) []func() frameworkresource.Resource {
	return []func() frameworkresource.Resource{
		posthogresource.NewAccessControl,
		posthogresource.NewAction,
		posthogresource.NewAlert,
		posthogresource.NewCohort,
		posthogresource.NewDashboard,
		posthogresource.NewDashboardLayout,
		posthogresource.NewEarlyAccessFeature,
		posthogresource.NewEndpoint,
		posthogresource.NewErrorTrackingAssignmentRule,
		posthogresource.NewErrorTrackingGroupingRule,
		posthogresource.NewErrorTrackingIssueTagRule,
		posthogresource.NewErrorTrackingSeverityRule,
		posthogresource.NewErrorTrackingSuppressionRule,
		posthogresource.NewExperiment,
		posthogresource.NewExternalDataSource,
		posthogresource.NewFeatureFlag,
		posthogresource.NewHogFunction,
		posthogresource.NewInsight,
		posthogresource.NewInsightVariable,
		posthogresource.NewLogsAlert,
		posthogresource.NewLogsAlertDestination,
		posthogresource.NewOrganizationMember,
		posthogresource.NewProject,
		posthogresource.NewProjectDefaultAccess,
		posthogresource.NewProjectMember,
		posthogresource.NewProjectSettings,
		posthogresource.NewProxyRecord,
		posthogresource.NewRole,
		posthogresource.NewRoleMembership,
		posthogresource.NewSubscription,
		posthogresource.NewSurvey,
		posthogresource.NewWarehouseTable,
		posthogresource.NewWorkflow,
		posthogresource.NewWorkloadTrustPolicy,
	}
}

func (p *PostHogProvider) EphemeralResources(_ context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}

func (p *PostHogProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		posthogdatasource.NewFeatureFlags,
		posthogdatasource.NewInsight,
		posthogdatasource.NewRole,
		posthogdatasource.NewUser,
	}
}

func (p *PostHogProvider) Functions(_ context.Context) []func() function.Function {
	return []func() function.Function{}
}
