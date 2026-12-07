// SPDX-FileCopyrightText: 2024 SAP SE or an SAP affiliate company and Greenhouse contributors
// SPDX-License-Identifier: Apache-2.0

package plugin

import (
	"context"
	"fmt"
	"slices"

	helmv2 "github.com/fluxcd/helm-controller/api/v2"
	"github.com/pkg/errors"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	greenhouseapis "github.com/cloudoperators/greenhouse/api"
	greenhousemetav1alpha1 "github.com/cloudoperators/greenhouse/api/meta/v1alpha1"
	greenhousev1alpha1 "github.com/cloudoperators/greenhouse/api/v1alpha1"
	"github.com/cloudoperators/greenhouse/internal/clientutil"
)

// exposedConditions are the conditions that are exposed in the StatusConditions of the Plugin.
var exposedConditions = []greenhousemetav1alpha1.ConditionType{
	greenhousemetav1alpha1.ReadyCondition,
	greenhousev1alpha1.HelmReleaseCreatedCondition,
	greenhousev1alpha1.HelmReleaseDeployedCondition,
	greenhousev1alpha1.ExposedServicesSyncedCondition,
}

// deprecatedConditions are conditions that have been removed and should be cleaned up from existing plugins.
var deprecatedConditions = []greenhousemetav1alpha1.ConditionType{
	"StatusUpToDate",
	"WorkloadReady",
	"HelmChartTestSucceeded",
	"ClusterAccessReady",
	"HelmReconcileFailed",
	"HelmDriftDetected",
	"WaitingForDependencies",
	"RetriesExhausted",
}

// InitPluginStatus initializes all empty Plugin Conditions to "unknown" and removes deprecated conditions.
func InitPluginStatus(plugin *greenhousev1alpha1.Plugin) greenhousev1alpha1.PluginStatus {
	// Remove deprecated conditions from existing plugins
	for _, t := range deprecatedConditions {
		plugin.RemoveCondition(t)
	}
	for _, t := range exposedConditions {
		if plugin.Status.GetConditionByType(t) == nil {
			plugin.SetCondition(greenhousemetav1alpha1.UnknownCondition(t, "", ""))
		}
	}
	if plugin.Status.HelmReleaseStatus == nil {
		plugin.Status.HelmReleaseStatus = &greenhousev1alpha1.HelmReleaseStatus{Status: "unknown"}
	}
	return plugin.Status
}

// initClientGetter returns a RestClientGetter & Cluster for the given Plugin.
// If the Plugin has a clusterName set, the RestClientGetter is initialized from the cluster secret.
// Otherwise, the RestClientGetter is initialized with in-cluster config
func initClientGetter(
	ctx context.Context,
	k8sClient client.Client,
	kubeClientOpts []clientutil.KubeClientOption,
	plugin *greenhousev1alpha1.Plugin,
	workloadIdentityEnabled bool,
) (genericclioptions.RESTClientGetter, *greenhousev1alpha1.Cluster, error) {

	// early return if spec.clusterName is not set
	if plugin.Spec.ClusterName == "" {
		restClientGetter, err := clientutil.NewRestClientGetterForInCluster(plugin.Spec.ReleaseNamespace, kubeClientOpts...)
		if err != nil {
			err = fmt.Errorf("cannot access greenhouse cluster: %w", err)
			plugin.SetCondition(greenhousemetav1alpha1.FalseCondition(
				greenhousev1alpha1.HelmReleaseCreatedCondition, greenhousev1alpha1.ClusterAccessFailedReason, err.Error()))
			return nil, nil, err
		}
		c := plugin.Status.GetConditionByType(greenhousev1alpha1.HelmReleaseCreatedCondition)
		if c != nil && c.Reason == greenhousev1alpha1.ClusterAccessFailedReason {
			plugin.SetCondition(greenhousemetav1alpha1.TrueCondition(
				greenhousev1alpha1.HelmReleaseCreatedCondition, "", ""))
		}
		return restClientGetter, nil, nil
	}

	// get restClientGetter from cluster if clusterName is set
	cluster := new(greenhousev1alpha1.Cluster)
	err := k8sClient.Get(ctx, types.NamespacedName{Namespace: plugin.Namespace, Name: plugin.Spec.ClusterName}, cluster)
	if err != nil {
		err = fmt.Errorf("failed to get cluster %s: %w", plugin.Spec.ClusterName, err)
		plugin.SetCondition(greenhousemetav1alpha1.FalseCondition(
			greenhousev1alpha1.HelmReleaseCreatedCondition, greenhousev1alpha1.ClusterAccessFailedReason, err.Error()))
		return nil, nil, err
	}

	readyConditionInCluster := cluster.Status.GetConditionByType(greenhousemetav1alpha1.ReadyCondition)
	if readyConditionInCluster == nil || readyConditionInCluster.Status != metav1.ConditionTrue {
		err = fmt.Errorf("cluster %s is not ready", plugin.Spec.ClusterName)
		plugin.SetCondition(greenhousemetav1alpha1.FalseCondition(
			greenhousev1alpha1.HelmReleaseCreatedCondition, greenhousev1alpha1.ClusterAccessFailedReason, err.Error()))
		return nil, nil, err
	}

	payloadSchedulable := cluster.Status.GetConditionByType(greenhousev1alpha1.PayloadSchedulable)
	if payloadSchedulable != nil && payloadSchedulable.IsFalse() {
		err = fmt.Errorf("cluster %s payload is not schedulable: %s", plugin.Spec.ClusterName, payloadSchedulable.Message)
		plugin.SetCondition(greenhousemetav1alpha1.FalseCondition(
			greenhousev1alpha1.HelmReleaseCreatedCondition, greenhousev1alpha1.ClusterPayloadNotSchedulableReason, err.Error()))
		return nil, nil, err
	}

	secret := corev1.Secret{}
	err = k8sClient.Get(ctx, types.NamespacedName{Namespace: plugin.Namespace, Name: plugin.Spec.ClusterName}, &secret)
	if err != nil {
		err = fmt.Errorf("failed to get secret for cluster %s: %w", plugin.Spec.ClusterName, err)
		plugin.SetCondition(greenhousemetav1alpha1.FalseCondition(
			greenhousev1alpha1.HelmReleaseCreatedCondition, greenhousev1alpha1.ClusterAccessFailedReason, err.Error()))
		return nil, nil, err
	}
	var restClientGetter genericclioptions.RESTClientGetter
	if workloadIdentityEnabled && cluster.Annotations[greenhouseapis.ClusterConnectivityAnnotation] == greenhouseapis.ClusterConnectivityOIDC {
		restClientGetter, err = clientutil.NewRestClientGetterForWI(ctx, k8sClient, &secret, plugin.Spec.ReleaseNamespace, kubeClientOpts...)
	} else {
		restClientGetter, err = clientutil.NewRestClientGetterFromSecret(&secret, plugin.Spec.ReleaseNamespace, kubeClientOpts...)
	}
	if err != nil {
		err = fmt.Errorf("cannot access cluster %s: %w", plugin.Spec.ClusterName, err)
		plugin.SetCondition(greenhousemetav1alpha1.FalseCondition(
			greenhousev1alpha1.HelmReleaseCreatedCondition, greenhousev1alpha1.ClusterAccessFailedReason, err.Error()))
		return nil, nil, err
	}
	c := plugin.Status.GetConditionByType(greenhousev1alpha1.HelmReleaseCreatedCondition)
	if c != nil && c.Reason == greenhousev1alpha1.ClusterAccessFailedReason {
		plugin.SetCondition(greenhousemetav1alpha1.TrueCondition(
			greenhousev1alpha1.HelmReleaseCreatedCondition, "", ""))
	}
	return restClientGetter, cluster, nil
}

func getPortForExposedService(o runtime.Object) (*corev1.ServicePort, error) {
	svc, err := convertRuntimeObject[corev1.Service](o)
	if err != nil {
		return nil, err
	}

	if len(svc.Spec.Ports) == 0 {
		return nil, errors.New("service has no ports")
	}

	// Check for matching of named port set by label
	var namedPort = svc.Annotations[greenhouseapis.AnnotationKeyExposedNamedPort]

	if namedPort != "" {
		for _, port := range svc.Spec.Ports {
			if port.Name == namedPort {
				return port.DeepCopy(), nil
			}
		}
	}

	// Default to first port
	return svc.Spec.Ports[0].DeepCopy(), nil
}

func getURLForExposedIngress(o runtime.Object) (url string, err error) {
	ingress, err := convertRuntimeObject[networkingv1.Ingress](o)
	if err != nil {
		return "", err
	}

	if len(ingress.Spec.Rules) == 0 {
		return "", errors.New("ingress has no rules")
	}

	var host string
	if specificHost := ingress.Annotations[greenhouseapis.AnnotationKeyExposedIngressHost]; specificHost != "" {
		for _, rule := range ingress.Spec.Rules {
			if rule.Host == specificHost {
				host = rule.Host
				break
			}
		}
		if host == "" {
			return "", fmt.Errorf("specified host %q not found in ingress rules", specificHost)
		}
	} else {
		if ingress.Spec.Rules[0].Host == "" {
			return "", errors.New("first ingress rule has no host")
		}
		host = ingress.Spec.Rules[0].Host
	}

	protocol := "http"
	for _, tls := range ingress.Spec.TLS {
		if len(tls.Hosts) == 0 || slices.Contains(tls.Hosts, host) {
			protocol = "https"
			break
		}
	}

	return fmt.Sprintf("%s://%s", protocol, host), nil
}

func getURLForExposedGatewayRoutes(o runtime.Object) (url string, err error) {
	route, err := convertRuntimeObject[gatewayv1.HTTPRoute](o)
	if err != nil {
		return "", err
	}

	if len(route.Spec.Hostnames) == 0 {
		return "", errors.New("HTTPRoute has no hostnames")
	}

	var host string
	if specificHost := route.Annotations[greenhouseapis.AnnotationKeyExposedIngressHost]; specificHost != "" {
		for _, name := range route.Spec.Hostnames {
			if string(name) == specificHost {
				host = string(name)
				break
			}
		}
		if host == "" {
			return "", fmt.Errorf("specified host %q not found in HTTPRoute hostnames", specificHost)
		}
	} else {
		if route.Spec.Hostnames[0] == "" {
			return "", errors.New("first HTTPRoute hostname is empty")
		}
		host = string(route.Spec.Hostnames[0])
	}

	return fmt.Sprintf("https://%s", host), nil
}

func convertRuntimeObject[T any](o any) (*T, error) {
	switch obj := o.(type) {
	case *T:
		// If it's already the target type, no conversion needed
		return obj, nil
	case *unstructured.Unstructured:
		// If it's an unstructured object, convert it to the target type.
		var target T
		err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &target)
		return &target, errors.Wrap(err, fmt.Sprintf("failed to convert to %T from unstructured object", target))
	default:
		return nil, fmt.Errorf("unsupported runtime.Object type: %T", obj)
	}
}

// resolvePluginDependencies transforms the WaitFor PluginRefs so that only Plugin names are set in the output and returns flux HelmRelease dependencies.
func resolvePluginDependencies(dependencies []greenhousev1alpha1.WaitForItem, clusterName string) []helmv2.DependencyReference {
	out := make([]helmv2.DependencyReference, len(dependencies))

	for i, pluginRef := range dependencies {
		// The name of the HelmRelease is the same as the name of the Plugin.
		dependencyName := pluginRef.Name
		if pluginRef.PluginPreset != "" {
			dependencyName = buildPluginName(pluginRef.PluginPreset, clusterName)
		}
		out[i] = helmv2.DependencyReference{
			Name: dependencyName,
		}
	}

	return out
}
