package automation

import (
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Resources returns the area's managed resources.
func Resources() []func() resource.Resource {
	return []func() resource.Resource{NewAutomationResource}
}

// DataSources returns the area's data sources.
func DataSources() []func() datasource.DataSource {
	return []func() datasource.DataSource{NewAutomationDataSource, NewAutomationsDataSource, NewAutomationRunsDataSource}
}

// ListResources returns the area's list resources.
func ListResources() []func() list.ListResource {
	return []func() list.ListResource{NewAutomationListResource}
}

// Actions returns the area's actions.
func Actions() []func() action.Action {
	return []func() action.Action{NewAutomationStopAction, NewAutomationDuplicateAction, NewAutomationRunCancelAction}
}

// EphemeralResources returns the area's ephemeral resources.
func EphemeralResources() []func() ephemeral.EphemeralResource { return nil }
