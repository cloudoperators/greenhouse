// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and Greenhouse contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync/atomic"

	"helm.sh/helm/v3/pkg/release"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"

	helmv2 "github.com/fluxcd/helm-controller/api/v2"

	greenhouseapis "github.com/cloudoperators/greenhouse/api"
	greenhousev1alpha1 "github.com/cloudoperators/greenhouse/api/v1alpha1"
	"github.com/cloudoperators/greenhouse/internal/clientutil"
	"github.com/cloudoperators/greenhouse/internal/common"
	"github.com/cloudoperators/greenhouse/internal/features"
	"github.com/cloudoperators/greenhouse/internal/flux"
	"github.com/cloudoperators/greenhouse/internal/helm"
	"github.com/cloudoperators/greenhouse/internal/util"
	"github.com/cloudoperators/greenhouse/pkg/lifecycle"
	"github.com/cloudoperators/greenhouse/pkg/predicates"
)

// PluginReconciler reconciles a Plugin object.
type PluginReconciler struct {
	client.Client
	KubeRuntimeOpts     clientutil.RuntimeOptions
	kubeClientOpts      []clientutil.KubeClientOption
	OCIMirroringEnabled bool
	StoragePath         string
	HTTPRetry           int
	artifactory         flux.IArtifactory

	MaxConcurrentReconciles int
	WorkloadIdentityEnabled bool
	ReleaseEventsEnabled    bool
	FeatureFlagsName        string
	FeatureFlagsNamespace   string
	workloadIdentityEnabled atomic.Bool
	apiReader               client.Reader
}

//+kubebuilder:rbac:groups=greenhouse.sap,resources=plugindefinitions,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=greenhouse.sap,resources=clusterplugindefinitions,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=greenhouse.sap,resources=plugins,verbs=get;list;watch;create;update;patch;delete
//+kubebuilder:rbac:groups=greenhouse.sap,resources=plugins/status;,verbs=get;update;patch
//+kubebuilder:rbac:groups=greenhouse.sap,resources=plugins/finalizers,verbs=update
//+kubebuilder:rbac:groups=greenhouse.sap,resources=clusters;teams,verbs=get;list;watch
//+kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch
//+kubebuilder:rbac:groups="",resources=serviceaccounts/token,verbs=create
//+kubebuilder:rbac:groups="events.k8s.io",resources=events,verbs=get;list;watch;create;patch;update
// +kubebuilder:rbac:groups=helm.toolkit.fluxcd.io,resources=helmreleases,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=helm.toolkit.fluxcd.io,resources=helmreleases/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=helm.toolkit.fluxcd.io,resources=helmreleases/finalizers,verbs=get;create;update;patch;delete
// +kubebuilder:rbac:groups=source.toolkit.fluxcd.io,resources=helmcharts,verbs=get;list;watch
// +kubebuilder:rbac:groups=source.toolkit.fluxcd.io,resources=ocirepositories,verbs=get;list;watch
// +kubebuilder:rbac:groups="events.k8s.io",resources=events,verbs=create;patch

// These broad permissions are required as the controller manages Helm charts which contain arbitrary Kubernetes resources.
//+kubebuilder:rbac:groups=*,resources=*,verbs=*

// SetupWithManager sets up the controller with the Manager.
func (r *PluginReconciler) SetupWithManager(name string, mgr ctrl.Manager) error {
	r.Client = mgr.GetClient()
	r.kubeClientOpts = []clientutil.KubeClientOption{
		clientutil.WithRuntimeOptions(r.KubeRuntimeOpts),
		clientutil.WithPersistentConfig(),
	}

	// index Plugins by the ClusterName field for faster lookups
	if err := mgr.GetFieldIndexer().IndexField(context.Background(), &greenhousev1alpha1.Plugin{}, greenhouseapis.PluginClusterNameField, func(rawObj client.Object) []string {
		// Extract the TeamRole name from the TeamRoleBinding Spec, if one is provided
		plugin, ok := rawObj.(*greenhousev1alpha1.Plugin)
		if plugin.Spec.ClusterName == "" || !ok {
			return nil
		}
		return []string{plugin.Spec.ClusterName}
	}); err != nil {
		return err
	}

	r.artifactory = flux.NewArtifactory(ctrl.Log.WithName("artifactory"), r.StoragePath, r.HTTPRetry)
	r.workloadIdentityEnabled.Store(r.WorkloadIdentityEnabled)
	r.apiReader = mgr.GetAPIReader()

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(controller.Options{
			MaxConcurrentReconciles: r.MaxConcurrentReconciles,
		}).
		For(&greenhousev1alpha1.Plugin{}).
		// Reconcile on owned flux HelmRelease changes.
		Owns(&helmv2.HelmRelease{}, builder.WithPredicates(predicates.PredicateFluxHelmReleaseStatus())).
		// If a ClusterPluginDefinition was changed, reconcile relevant Plugins.
		Watches(
			&greenhousev1alpha1.ClusterPluginDefinition{},
			handler.EnqueueRequestsFromMapFunc(r.enqueueAllPluginsForClusterPluginDefinition),
		).
		// If a PluginDefinition was changed, reconcile relevant Plugins.
		Watches(
			&greenhousev1alpha1.PluginDefinition{},
			handler.EnqueueRequestsFromMapFunc(r.enqueueAllPluginsForPluginDefinition),
		).
		// Clusters and teams are passed as values to each Helm operation. Reconcile on change.
		Watches(
			&greenhousev1alpha1.Cluster{},
			handler.EnqueueRequestsFromMapFunc(r.enqueueAllPluginsForCluster),
			builder.WithPredicates(predicates.PredicateClusterReadyStatusChange()),
		).
		Watches(
			&greenhousev1alpha1.Team{},
			handler.EnqueueRequestsFromMapFunc(r.enqueueAllPluginsInNamespace),
			builder.WithPredicates(predicate.GenerationChangedPredicate{}),
		).
		// Watch the feature flags ConfigMap to hot-reload the workload identity feature gate.
		Watches(
			&corev1.ConfigMap{},
			handler.EnqueueRequestsFromMapFunc(r.reloadFeatureFlags),
			builder.WithPredicates(predicates.PredicateHasLabelWithValue(greenhouseapis.LabelKeyFeatureFlags, "true")),
		).
		Complete(r)
}

func (r *PluginReconciler) reloadFeatureFlags(ctx context.Context, _ client.Object) []ctrl.Request {
	featureFlags, err := features.NewFeatures(ctx, r.Client, r.FeatureFlagsName, r.FeatureFlagsNamespace)
	if err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "failed reloading feature flags")
		return nil
	}
	r.workloadIdentityEnabled.Store(featureFlags.IsWorkloadIdentityEnabled())

	clusters := &greenhousev1alpha1.ClusterList{}
	if err := r.List(ctx, clusters); err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "failed listing clusters after a feature flag change")
		return nil
	}
	requests := make([]ctrl.Request, 0, len(clusters.Items))
	for _, cluster := range clusters.Items {
		if cluster.Annotations[greenhouseapis.ClusterConnectivityAnnotation] != greenhouseapis.ClusterConnectivityOIDC {
			continue
		}
		requests = append(requests, r.enqueueAllPluginsForCluster(ctx, &cluster)...)
	}
	return requests
}

func (r *PluginReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	return lifecycle.Reconcile(ctx, r.Client, req.NamespacedName, &greenhousev1alpha1.Plugin{}, r, r.setConditions())
}

func (r *PluginReconciler) setConditions() lifecycle.Conditioner {
	return func(ctx context.Context, resource lifecycle.RuntimeObject) {
		logger := ctrl.LoggerFrom(ctx)
		plugin, ok := resource.(*greenhousev1alpha1.Plugin)
		if !ok {
			logger.Error(errors.New("resource is not a Plugin"), "status setup failed")
			return
		}

		readyCondition := r.computeReadyConditionFlux(ctx, plugin)
		updatePluginReadyMetric(plugin, readyCondition.Status == metav1.ConditionTrue)

		ownerLabelCondition := util.ComputeOwnerLabelCondition(ctx, r.Client, plugin)
		util.UpdateOwnedByLabelMissingMetric(plugin, ownerLabelCondition.IsFalse())

		plugin.Status.SetConditions(readyCondition, ownerLabelCondition)
	}
}

// reconcileTechnicalLabels ensures the plugin has the correct technical labels based on its status.
func (r *PluginReconciler) reconcileTechnicalLabels(ctx context.Context, plugin *greenhousev1alpha1.Plugin) error {
	_, err := clientutil.Patch(ctx, r.Client, plugin, func() error {
		labels := plugin.GetLabels()
		if labels == nil {
			labels = make(map[string]string)
		}

		if plugin.Status.UIApplication != nil {
			labels[greenhouseapis.LabelKeyUIPlugin] = "true"
		} else {
			delete(labels, greenhouseapis.LabelKeyUIPlugin)
		}

		if len(plugin.Status.ExposedServices) > 0 {
			labels[greenhouseapis.LabelKeyPluginExposedServices] = "true"
		} else {
			delete(labels, greenhouseapis.LabelKeyPluginExposedServices)
		}

		plugin.SetLabels(labels)

		return nil
	})

	return err
}

func (r *PluginReconciler) EnsureDeleted(ctx context.Context, resource lifecycle.RuntimeObject) (ctrl.Result, lifecycle.ReconcileResult, error) {
	plugin := resource.(*greenhousev1alpha1.Plugin)
	result, lifecycleResult, err := r.EnsureFluxDeleted(ctx, plugin)
	if lifecycleResult == lifecycle.Success && err == nil {
		deletePluginReadyMetric(plugin)
	} else {
		util.UpdatePluginReconcileTotalMetric(plugin, util.MetricResultError)
	}
	return result, lifecycleResult, err
}

func (r *PluginReconciler) EnsureCreated(ctx context.Context, resource lifecycle.RuntimeObject) (ctrl.Result, lifecycle.ReconcileResult, error) {
	plugin := resource.(*greenhousev1alpha1.Plugin)
	InitPluginStatus(plugin)
	res, lifecycleResult, err := r.EnsureFluxCreated(ctx, plugin)
	switch lifecycleResult {
	case lifecycle.Success:
		util.UpdatePluginReconcileTotalMetric(plugin, util.MetricResultSuccess)
	default:
		util.UpdatePluginReconcileTotalMetric(plugin, util.MetricResultError)
	}
	return res, lifecycleResult, err
}

func (r *PluginReconciler) EnsureSuspended(ctx context.Context, resource lifecycle.RuntimeObject) (ctrl.Result, error) {
	plugin := resource.(*greenhousev1alpha1.Plugin)
	return r.EnsureFluxSuspended(ctx, plugin)
}

// enqueueAllPluginsForCluster enqueues all Plugins which have .spec.clusterName set to the name of the given Cluster.
func (r *PluginReconciler) enqueueAllPluginsForCluster(ctx context.Context, o client.Object) []ctrl.Request {
	listOpts := &client.ListOptions{
		FieldSelector: fields.OneTermEqualSelector(greenhouseapis.PluginClusterNameField, o.GetName()),
		Namespace:     o.GetNamespace(),
	}
	return ListPluginsAsReconcileRequests(ctx, r.Client, listOpts)
}

func (r *PluginReconciler) enqueueAllPluginsInNamespace(ctx context.Context, o client.Object) []ctrl.Request {
	return ListPluginsAsReconcileRequests(ctx, r.Client, client.InNamespace(o.GetNamespace()))
}

func (r *PluginReconciler) enqueueAllPluginsForClusterPluginDefinition(ctx context.Context, o client.Object) []ctrl.Request {
	return ListPluginsAsReconcileRequests(
		ctx,
		r.Client,
		client.MatchingLabels{greenhouseapis.LabelKeyClusterPluginDefinition: o.GetName()},
	)
}

func (r *PluginReconciler) enqueueAllPluginsForPluginDefinition(ctx context.Context, o client.Object) []ctrl.Request {
	return ListPluginsAsReconcileRequests(
		ctx,
		r.Client,
		client.MatchingLabels{greenhouseapis.LabelKeyPluginDefinition: o.GetName()},
		client.InNamespace(o.GetNamespace()),
	)
}

func ListPluginsAsReconcileRequests(ctx context.Context, c client.Client, listOpts ...client.ListOption) []ctrl.Request {
	var pluginList = new(greenhousev1alpha1.PluginList)
	if err := c.List(ctx, pluginList, listOpts...); err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "failed to list Plugins for reconcile requests")
		return nil
	}
	res := make([]ctrl.Request, len(pluginList.Items))
	for idx, plugin := range pluginList.Items {
		namespacedName := types.NamespacedName{Namespace: plugin.GetNamespace(), Name: plugin.GetName()}
		res[idx] = ctrl.Request{NamespacedName: namespacedName}
	}
	return res
}

// getExposedServicesForPluginFromHelmRelease returns a map of exposed services for a plugin from a Helm release.
// The exposed services are collected from Helm release manifest and not from the template to make sure they are deployed.
func getExposedServicesForPluginFromHelmRelease(restClientGetter genericclioptions.RESTClientGetter, helmRelease *release.Release, plugin *greenhousev1alpha1.Plugin) (map[string]greenhousev1alpha1.Service, error) {
	// Collect exposed services from the manifest.
	exposedServiceList, err := helm.ObjectMapFromRelease(restClientGetter, helmRelease, &helm.ManifestObjectFilter{
		APIVersion: "v1",
		Kind:       "Service",
		Annotations: map[string]string{
			greenhouseapis.AnnotationKeyExpose: "true",
		},
	})
	if err != nil {
		return nil, err
	}
	var exposedServices = make(map[string]greenhousev1alpha1.Service, 0)
	if len(exposedServiceList) == 0 {
		return exposedServices, nil
	}
	if plugin.Spec.ClusterName == "" {
		return nil, errors.New("plugin does not have ClusterName")
	}
	for _, svc := range exposedServiceList {
		svcPort, err := getPortForExposedService(svc.Object)
		if err != nil {
			return nil, err
		}
		namespace := svc.Namespace
		if namespace == "" {
			namespace = helmRelease.Namespace // default namespace to release namespace
		}
		exposedURL := common.URLForExposedServiceInPlugin(svc.Name, plugin)
		exposedServices[exposedURL] = greenhousev1alpha1.Service{
			Namespace: namespace,
			Name:      svc.Name,
			Protocol:  svcPort.AppProtocol,
			Port:      svcPort.Port,
			Type:      greenhousev1alpha1.ServiceTypeService,
		}
	}
	return exposedServices, nil
}

// getExposedIngressesForPluginFromHelmRelease discovers ingress resources from a Helm release that are marked for exposure.
// It searches for ingresses with the annotation "greenhouse.sap/expose": "true" and extracts their URLs.
//
// For each discovered ingress:
// - Automatically detects HTTPS protocol based on TLS configuration
// - Selects the host using greenhouse.sap/exposed-host annotation or defaults to the first host rule
// - Constructs complete URLs with protocol (http:// or https://)
// - Returns them as Service entries with type ServiceTypeIngress (port set to 0 as not applicable)
//
// The function filters ingresses from the Helm release manifest (not templates) to ensure they are actually deployed.
func getExposedIngressesForPluginFromHelmRelease(restClientGetter genericclioptions.RESTClientGetter, helmRelease *release.Release) (map[string]greenhousev1alpha1.Service, error) {
	exposedIngressList, err := helm.ObjectMapFromRelease(restClientGetter, helmRelease, &helm.ManifestObjectFilter{
		APIVersion: "v1",
		Kind:       "Ingress",
		Annotations: map[string]string{
			greenhouseapis.AnnotationKeyExpose: "true",
		},
	})
	if err != nil {
		return nil, err
	}

	var exposedServices = make(map[string]greenhousev1alpha1.Service, 0)
	for _, ingress := range exposedIngressList {
		fullURL, err := getURLForExposedIngress(ingress.Object)
		if err != nil {
			return nil, err
		}

		namespace := ingress.Namespace
		if namespace == "" {
			namespace = helmRelease.Namespace
		}

		exposedServices[fullURL] = greenhousev1alpha1.Service{
			Namespace: namespace,
			Name:      ingress.Name,
			Type:      greenhousev1alpha1.ServiceTypeIngress,
		}
	}
	return exposedServices, nil
}

func getExposedGatewayRoutesForPluginFromHelmRelease(restClientGetter genericclioptions.RESTClientGetter, helmRelease *release.Release) (map[string]greenhousev1alpha1.Service, error) {
	httpRouteList, err := helm.ObjectMapFromRelease(restClientGetter, helmRelease, &helm.ManifestObjectFilter{
		APIVersion: "gateway.networking.k8s.io/v1",
		Kind:       "HTTPRoute",
		Annotations: map[string]string{
			greenhouseapis.AnnotationKeyExpose: "true",
		},
	})
	if err != nil {
		return nil, err
	}

	var exposedServices = make(map[string]greenhousev1alpha1.Service, 0)
	for _, httpRoute := range httpRouteList {
		fullURL, err := getURLForExposedGatewayRoutes(httpRoute.Object)
		if err != nil {
			return nil, err
		}

		namespace := httpRoute.Namespace
		if namespace == "" {
			namespace = helmRelease.Namespace
		}

		exposedServices[fullURL] = greenhousev1alpha1.Service{
			Namespace: namespace,
			Name:      httpRoute.Name,
			Type:      greenhousev1alpha1.ServiceTypeHttpRoute,
		}
	}
	return exposedServices, nil
}

// getAllExposedServicesForPlugin aggregates all exposed services and ingresses for a plugin from its Helm release.
// This function combines two types of exposures into a unified map for Plugin.status.exposedServices:
//
// 1. Services (ServiceTypeService): Exposed via service-proxy for internal routing
//   - Discovered from services with "greenhouse.sap/expose" annotation
//   - URLs are generated using the service-proxy pattern
//
// 2. Ingresses (ServiceTypeIngress): Exposed directly via external URLs
//   - Discovered from ingresses with "greenhouse.sap/expose" annotation
//   - URLs are the actual ingress hostnames with proper protocol (http/https)
//   - Protocol automatically detected from TLS configuration
//
// If either service or ingress discovery encounters an error, the entire operation fails.
func getAllExposedServicesForPlugin(restClientGetter genericclioptions.RESTClientGetter, helmRelease *release.Release, plugin *greenhousev1alpha1.Plugin, exposeServices bool) (map[string]greenhousev1alpha1.Service, error) {
	var errorMessages []string
	exposedServices := make(map[string]greenhousev1alpha1.Service)

	if exposeServices {
		serviceList, err := getExposedServicesForPluginFromHelmRelease(restClientGetter, helmRelease, plugin)
		if err != nil {
			errorMessages = append(errorMessages, "services: "+err.Error())
		} else {
			maps.Copy(exposedServices, serviceList)
		}
	}

	ingressList, err := getExposedIngressesForPluginFromHelmRelease(restClientGetter, helmRelease)
	if err != nil {
		errorMessages = append(errorMessages, "ingresses: "+err.Error())
	} else {
		maps.Copy(exposedServices, ingressList)
	}

	routesList, err := getExposedGatewayRoutesForPluginFromHelmRelease(restClientGetter, helmRelease)
	if err != nil {
		errorMessages = append(errorMessages, "HTTPRoutes: "+err.Error())
	} else {
		maps.Copy(exposedServices, routesList)
	}

	if len(errorMessages) > 0 {
		return nil, fmt.Errorf("failed to get exposed resources: %s", strings.Join(errorMessages, "; "))
	}

	return exposedServices, nil
}
