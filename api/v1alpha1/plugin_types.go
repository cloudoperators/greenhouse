// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and Greenhouse contributors
// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	"slices"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	greenhousemetav1alpha1 "github.com/cloudoperators/greenhouse/api/meta/v1alpha1"
)

const PluginKind = "Plugin"

// PluginSpec defines the desired state of Plugin
type PluginSpec struct {
	// PluginDefinitionRef is the reference to the (Cluster-)PluginDefinition.
	PluginDefinitionRef PluginDefinitionReference `json:"pluginDefinitionRef"`

	// DisplayName is an optional name for the Plugin to be displayed in the Greenhouse UI.
	// This is especially helpful to distinguish multiple instances of a PluginDefinition in the same context.
	// Defaults to a normalized version of metadata.name.
	DisplayName string `json:"displayName,omitempty"`

	// Values are the values for a PluginDefinition instance.
	OptionValues []PluginOptionValue `json:"optionValues,omitempty"`

	// ClusterName is the name of the cluster the plugin is deployed to. If not set, the plugin is deployed to the greenhouse cluster.
	ClusterName string `json:"clusterName,omitempty"`

	// ReleaseNamespace is the namespace in the remote cluster to which the backend is deployed.
	// Defaults to the Greenhouse managed namespace if not set.
	ReleaseNamespace string `json:"releaseNamespace,omitempty"`

	// ReleaseName is the name of the helm release in the remote cluster to which the backend is deployed.
	// If the Plugin was already deployed, the Plugin's name is used as the release name.
	// If this Plugin is newly created, the releaseName is defaulted to the PluginDefinitions HelmChart name.
	// If the PluginDefinition does not exist yet when the Plugin is created, the Plugin's name is used as the release name.
	// +Optional
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="ReleaseName is immutable"
	// +kubebuilder:validation:MaxLength=53
	ReleaseName string `json:"releaseName,omitempty"`

	// Timeout is the timeout for individual Helm operations, including waiting for resources to become ready.
	// Defaults to 5m when not set. The value must be a duration greater than 1m, using s, m, or h units.
	// +Optional
	// +kubebuilder:default="5m"
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(s|m|h))+$"
	// +kubebuilder:validation:XValidation:rule="duration(self) > duration('1m')",message="timeout must be greater than 1m"
	Timeout *metav1.Duration `json:"timeout,omitempty"`

	// DeletionPolicy defines how Helm Releases created by a Plugin are handled upon deletion of the Plugin.
	// Supported values are "Delete" and "Retain". If not set, defaults to "Delete".
	// +Optional
	// +kubebuilder:default=Delete
	// +kubebuilder:validation:Enum=Delete;Retain
	DeletionPolicy string `json:"deletionPolicy,omitempty"`

	// WaitFor defines other Plugins to wait for before installing this Plugin.
	WaitFor []WaitForItem `json:"waitFor,omitempty"`

	// IgnoreDifferences defines paths to ignore when detecting drift between desired and actual state.
	// +Optional
	IgnoreDifferences []IgnoreDifference `json:"ignoreDifferences,omitempty"`
}

// PluginOptionValue is the value for a PluginOption.
type PluginOptionValue struct {
	// Name of the values.
	Name string `json:"name"`
	// Value is the actual value in plain text.
	Value *apiextensionsv1.JSON `json:"value,omitempty"`
	// ValueFrom references value in another source.
	ValueFrom *PluginValueFromSource `json:"valueFrom,omitempty"`
}

// PluginValueFromSource defines how to extract dynamic values
// +kubebuilder:validation:XValidation:rule="has(self.secret)",message="secret must be set"
type PluginValueFromSource struct {
	// Secret references the v1.Secret containing the value that needs to be extracted
	Secret *SecretKeyReference `json:"secret,omitempty"`
}

// ExternalValueSource defines how to extract values from external resources
// +kubebuilder:validation:ExactlyOneOf=name;selector
type ExternalValueSource struct {
	// Kind is the resource kind to target
	// if not set, defaults to the same kind as the referencing resource (Plugin or PluginPreset)
	// +Optional
	// +kubebuilder:validation:Enum=Plugin;PluginPreset
	Kind string `json:"kind,omitempty"`

	// Name is the name of the resource to target
	// this field is mutually exclusive with LabelSelector
	// +Optional
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name,omitempty"`

	// Selector selects the resources to target based on labels
	// this field is mutually exclusive with Name
	// +Optional
	Selector *metav1.LabelSelector `json:"selector,omitempty"`

	// Expression is a CEL expression to extract the value from the referenced resource
	// +kubebuilder:validation:Required
	Expression string `json:"expression"`
}

// IgnoreDifference defines a set of paths to ignore for matching resources.
type IgnoreDifference struct {
	// Group matches the APIVersion group of the resources to ignore.
	// +Optional
	Group string `json:"group,omitempty"`
	// Version matches the APIVersion version of the resources to ignore.
	// +Optional
	Version string `json:"version,omitempty"`
	// Kind matches the Kind of the resources to ignore.
	// +Optional
	Kind string `json:"kind,omitempty"`
	// Name matches the name of the resources to ignore.
	// +Optional
	Name string `json:"name,omitempty"`
	// Paths is a list of JSON paths to ignore when detecting drifts.
	// +kubebuilder:validation:Required
	Paths []string `json:"paths,omitempty"`
}

// ValueJSON returns the value as JSON.
func (v *PluginOptionValue) ValueJSON() string {
	if v.Value == nil {
		return ""
	}
	return string(v.Value.Raw)
}

const (

	// HelmReleaseCreatedCondition reflects that the Flux HelmRelease has been successfully created.
	HelmReleaseCreatedCondition greenhousemetav1alpha1.ConditionType = "HelmReleaseCreated"

	// ExposedServicesSyncedCondition reflects that the list of exposed services is up to date with the services defined in the Helm chart.
	ExposedServicesSyncedCondition greenhousemetav1alpha1.ConditionType = "ExposedServicesSynced"

	// ExposedServicesDisabledReason is used as a reason for ExposedServicesSyncedCondition when exposed services are disabled for the cluster.
	ExposedServicesDisabledReason greenhousemetav1alpha1.ConditionReason = "ExposedServicesDisabled"

	// HelmReleaseDeployedCondition reflects that the HelmRelease has been successfully released on the target cluster.
	HelmReleaseDeployedCondition greenhousemetav1alpha1.ConditionType = "HelmReleaseDeployed"

	// PluginDefinitionNotAvailableReason is set when the PluginDefinition is not found.
	PluginDefinitionNotAvailableReason greenhousemetav1alpha1.ConditionReason = "PluginDefinitionNotAvailable"

	// PluginDefinitionNotBackedByHelmChartReason is set when the PluginDefinition is not backed by a Helm chart.
	PluginDefinitionNotBackedByHelmChartReason greenhousemetav1alpha1.ConditionReason = "PluginDefinitionNotBackedByHelmChart"

	// HelmUninstallFailedReason is set when the Helm release could not be uninstalled.
	HelmUninstallFailedReason greenhousemetav1alpha1.ConditionReason = "HelmUninstallFailed"

	// OptionValueResolutionFailedReason is set when option values could not be resolved
	OptionValueResolutionFailedReason greenhousemetav1alpha1.ConditionReason = "OptionValueResolutionFailed"

	// PluginOptionValueInvalidReason is set when option values could not be converted to Helm values
	PluginOptionValueInvalidReason greenhousemetav1alpha1.ConditionReason = "PluginOptionValueInvalid"

	// PluginHelmTemplateFailedReason is set when templating the Helm chart for the Plugin failed.
	PluginHelmTemplateFailedReason greenhousemetav1alpha1.ConditionReason = "PluginHelmTemplateFailed"

	// FluxHelmReleaseConfigInvalidReason is set when the generated Flux HelmRelease manifest is invalid and cannot be applied to the cluster.
	FluxHelmReleaseConfigInvalidReason greenhousemetav1alpha1.ConditionReason = "FluxHelmReleaseConfigInvalid"

	// FluxHelmReleaseStalledReason is set when the Flux HelmRelease is stalled.
	FluxHelmReleaseStalledReason greenhousemetav1alpha1.ConditionReason = "FluxHelmReleaseStalled"

	// ClusterAccessFailedReason is set when the controller cannot access the target cluster.
	ClusterAccessFailedReason greenhousemetav1alpha1.ConditionReason = "ClusterAccessFailed"

	// ClusterPayloadNotSchedulableReason is set when the target cluster's PayloadSchedulable condition is False.
	ClusterPayloadNotSchedulableReason greenhousemetav1alpha1.ConditionReason = "ClusterPayloadNotSchedulable"

	// ImageReplicationFailedReason is set on HelmReleaseCreatedCondition when container image
	// pre-replication to the configured mirror registry has failed.
	ImageReplicationFailedReason greenhousemetav1alpha1.ConditionReason = "ImageReplicationFailed"

	// ReleaseEventSentCondition reflects whether the latest HelmRelease revision was sent as a release event.
	ReleaseEventSentCondition greenhousemetav1alpha1.ConditionType = "ReleaseEventSent"
)

// PluginStatus defines the observed state of Plugin
type PluginStatus struct {
	// HelmReleaseStatus reflects the status of the latest HelmChart release.
	// This is only configured if the pluginDefinition is backed by HelmChart.
	HelmReleaseStatus *HelmReleaseStatus `json:"helmReleaseStatus,omitempty"`

	// Version contains the latest pluginDefinition version the config was last applied with successfully.
	Version string `json:"version,omitempty"`

	// HelmChart contains a reference the helm chart used for the deployed pluginDefinition version.
	HelmChart *HelmChartReference `json:"helmChart,omitempty"`

	// UIApplication contains a reference to the frontend that is used for the deployed pluginDefinition version.
	UIApplication *UIApplicationReference `json:"uiApplication,omitempty"`

	// Weight configures the order in which Plugins are shown in the Greenhouse UI.
	Weight *int32 `json:"weight,omitempty"`

	// Description provides additional details of the plugin.
	Description string `json:"description,omitempty"`

	// ExposedServices provides an overview of the Plugins services that are centrally exposed.
	// It maps the exposed URL to the service found in the manifest.
	ExposedServices map[string]Service `json:"exposedServices,omitempty"`

	// StatusConditions contain the different conditions that constitute the status of the Plugin.
	greenhousemetav1alpha1.StatusConditions `json:"statusConditions,omitempty"`

	// LastReconciledAt contains the value when the reconcile was last triggered via annotation.
	// +Optional
	LastReconciledAt string `json:"lastReconciledAt,omitempty"`

	// ImageReplication contains a list of container image references that have been
	// successfully replicated to the configured mirror registry.
	// Used to skip redundant replication on subsequent reconciliations.
	// +Optional
	ImageReplication []string `json:"imageReplication,omitempty"`

	// ReleaseEvents tracks the last HelmRelease revision sent as a release event.
	ReleaseEvents *ReleaseEventsStatus `json:"releaseEvents,omitempty"`
}

// ReleaseEventsStatus is the release events state of a Plugin.
type ReleaseEventsStatus struct {
	// LastReportedDigest is the HelmRelease history digest reported last, or recorded when release events were switched on.
	LastReportedDigest string `json:"lastReportedDigest,omitempty"`
}

// ServiceType defines the type of exposed service.
// +kubebuilder:validation:Enum=service;ingress
type ServiceType string

const (
	// ServiceTypeService indicates the service is exposed via service-proxy.
	ServiceTypeService ServiceType = "service"
	// ServiceTypeIngress indicates the service is exposed via ingress.
	ServiceTypeIngress ServiceType = "ingress"
	// ServiceTypeHttpRoute indicates the service is exposed via HTTPRoute.
	ServiceTypeHttpRoute ServiceType = "httproute"
)

// Service references a Kubernetes service of a Plugin.
type Service struct {
	// Namespace is the namespace of the service in the target cluster.
	Namespace string `json:"namespace"`
	// Name is the name of the service in the target cluster.
	Name string `json:"name"`
	// Port is the port of the service. Zero for ingresses where port is not applicable.
	Port int32 `json:"port,omitempty"`
	// Protocol is the protocol of the service.
	Protocol *string `json:"protocol,omitempty"`
	// Type is the type of exposed service.
	// +kubebuilder:default="service"
	Type ServiceType `json:"type"`
}

// HelmReleaseStatus reflects the status of a Helm release.
type HelmReleaseStatus struct {
	// Status is the status of a HelmChart release.
	Status string `json:"status"`
	// FirstDeployed is the timestamp of the first deployment of the release.
	FirstDeployed metav1.Time `json:"firstDeployed,omitempty"`
	// LastDeployed is the timestamp of the last deployment of the release.
	LastDeployed metav1.Time `json:"lastDeployed,omitempty"`
	// PluginOptionChecksum is the checksum of plugin option values.
	PluginOptionChecksum string `json:"pluginOptionChecksum,omitempty"`
	// Diff contains the difference between the deployed helm chart and the helm chart in the last reconciliation
	Diff string `json:"diff,omitempty"`
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status
//+kubebuilder:printcolumn:name="Display name",type=string,JSONPath=`.spec.displayName`
//+kubebuilder:printcolumn:name="Plugin Definition",type=string,JSONPath=`.spec.pluginDefinitionRef.name`
//+kubebuilder:printcolumn:name="Cluster",type=string,JSONPath=`.spec.clusterName`
//+kubebuilder:printcolumn:name="Release Name",type=string,JSONPath=`.spec.releaseName`
//+kubebuilder:printcolumn:name="Release Namespace",type=string,JSONPath=`.spec.releaseNamespace`
//+kubebuilder:printcolumn:name="Ready",type="string",JSONPath=`.status.statusConditions.conditions[?(@.type == "Ready")].status`
//+kubebuilder:printcolumn:name="Version",type=string,JSONPath=`.status.version`
//+kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Plugin is the Schema for the plugins API
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.spec.releaseName) || has(self.spec.releaseName)", message="ReleaseName is required once set"
type Plugin struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   PluginSpec   `json:"spec,omitempty"`
	Status PluginStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true

// PluginList contains a list of Plugin
type PluginList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Plugin `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, &Plugin{}, &PluginList{})
		return nil
	})
}

func (o *Plugin) GetConditions() greenhousemetav1alpha1.StatusConditions {
	return o.Status.StatusConditions
}

func (o *Plugin) SetCondition(condition greenhousemetav1alpha1.Condition) {
	o.Status.SetConditions(condition)
}

func (o *Plugin) UpdateLastReconciledAtStatus(value string) {
	o.Status.LastReconciledAt = value
}

func (o *Plugin) GetReleaseName() string {
	if o.Spec.ReleaseName != "" {
		return o.Spec.ReleaseName
	}
	return o.Name
}

func (o *Plugin) RemoveCondition(conditionType greenhousemetav1alpha1.ConditionType) {
	o.Status.Conditions = slices.DeleteFunc(o.Status.Conditions, func(cond greenhousemetav1alpha1.Condition) bool {
		return cond.Type == conditionType
	})
}

func (o *Plugin) CanBeSuspended() bool {
	return true
}
