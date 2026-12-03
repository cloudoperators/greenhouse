---
title: "Clusters"
weight: 2
---

A Cluster represents an external Kubernetes cluster managed by Greenhouse. Clusters are onboarded to an Organization and can be targeted by Plugins and PluginPresets to deploy tooling such as monitoring or logging. Greenhouse also manages role-based access control (RBAC) on onboarded clusters, allowing Organization members to access them through a common identity provider.

## Example Cluster

```yaml
apiVersion: greenhouse.sap/v1alpha1
kind: Cluster
metadata:
  name: example-cluster
  namespace: example-organization
  labels:
    metadata.greenhouse.sap/region: europe
    metadata.greenhouse.sap/environment: production
spec:
  accessMode: direct
  mode: Default
  kubeConfig:
    maxTokenValidity: 72
```

## Writing a Cluster Spec

### `.spec.accessMode`

Configures how Greenhouse connects to the remote cluster. The only supported value is `direct`, meaning Greenhouse connects to the cluster's API server over the network.

### `.spec.mode`

Sets the operational mode of the cluster. Defaults to `Default` for clusters with worker nodes. Set to `Workerless` for control-plane-only clusters (such as Gardener etcd-only shoots) that have no worker nodes and cannot run workloads.

### `.spec.kubeConfig.maxTokenValidity`

Specifies the maximum duration in hours for which the access token Greenhouse uses to connect to the remote cluster remains valid. Greenhouse rotates the token automatically before it expires. Minimum value is `24`, maximum is `72`. Defaults to `72`.

## Cluster Status

Greenhouse writes the following fields to the Cluster status after onboarding.

### `.status.kubernetesVersion`

The Kubernetes version detected on the remote cluster.

### `.status.bearerTokenExpirationTimestamp`

The expiration time of the access token Greenhouse uses to connect to the remote cluster. Greenhouse rotates this token automatically. If rotation fails, the `ClusterTokenExpiry` alert fires.

### `.status.nodes`

A summary of node counts on the remote cluster: total nodes, ready nodes, and details of any non-ready nodes.

## Status Conditions

Greenhouse sets the following conditions on the Cluster to reflect its health. Each condition is either `True` or `False`.

### `Ready`

The overall health of the cluster. `True` when all other conditions are met.

### `KubeConfigValid`

Indicates whether the credentials Greenhouse uses to access the cluster are valid.

### `AllNodesReady`

Indicates whether all nodes in the remote cluster are ready.

### `PayloadSchedulable`

Indicates whether workloads can be scheduled on the cluster. Set to `False` for `Workerless` clusters.

### `PermissionsVerified`

Indicates whether the ServiceAccount Greenhouse uses on the remote cluster has the required permissions.

### `ManagedResourcesDeployed`

Indicates whether Greenhouse has successfully deployed its own resources onto the remote cluster (such as the namespace and ServiceAccount).

## Working with Clusters

### Setting Metadata Labels

Metadata labels are injected into every plugin deployed on the cluster as Helm values and PluginPreset expression variables. See [Using Metadata Labels and Expressions](./../../../user-guides/plugin/metadata-expressions) for details.

Cluster metadata is stored as Kubernetes resource labels with the `metadata.greenhouse.sap/` prefix. Add or update metadata labels on an existing Cluster using `kubectl`:

```bash
kubectl label cluster example-cluster \
  metadata.greenhouse.sap/region=europe \
  metadata.greenhouse.sap/environment=production \
  --namespace=example-organization
```

### Disabling service-proxy for a Cluster

Greenhouse allows exposing Kubernetes Ingress and Service resources on a remote cluster via [annotations](./../../../user-guides/plugin/plugin-deployment/#urls-for-exposed-services-and-ingresses). By default, all exposed Services and Ingresses are collected and added to the Plugin status.

Service exposure can be disabled for a Cluster by annotating it with `greenhouse.sap/service-proxy-disabled=true`. When disabled, Service URLs will no longer appear in the Plugin status. Ingress URLs are always collected and will still appear.

### Controlling deletion behavior with `greenhouse.sap/plugin-deletion`

By default, when a Cluster is deleted, Greenhouse uninstalls all Helm releases and removes all RBAC resources it created on the remote cluster. This behavior can be changed by annotating the Cluster with `greenhouse.sap/plugin-deletion`.

**Values:**
- `Delete` (default) — Greenhouse uninstalls all Helm releases and cleans up RBAC resources on the remote cluster before removing the Cluster resource.
- `Retain` — Greenhouse leaves all Helm releases and RBAC resources on the remote cluster as-is. Useful when the remote cluster will continue running independently after being removed from Greenhouse.

> **Note:** If the remote cluster is unreachable and the policy is `Delete`, the Cluster will be stuck in a deleting state until the connection is restored or the annotation is changed to `Retain`.

The Cluster-level annotation also affects individual Plugins. When set to `Retain` on the Cluster, it is propagated to all Plugins regardless of their own annotation. When set to `Delete`, each Plugin respects its own `greenhouse.sap/plugin-deletion` annotation — so a Plugin annotated with `Retain` will keep its Helm release even when the Cluster is deleted.

### Enabling workload identity for a Cluster

Greenhouse supports workload identity authentication for Clusters running on cloud providers. When enabled, Greenhouse authenticates to the remote cluster using the cloud provider identity of the pod running the Greenhouse operator, with no token storage or rotation needed.

To enable workload identity for a Cluster, annotate it with `greenhouse.sap/workload-identity=true`. The workload identity feature flag must also be enabled in the Greenhouse operator configuration.

> **Note:** Workload identity requires both clusters to be on a cloud provider that supports it. It is not available for on-premise or bare metal clusters.

## Monitoring & Alerts

Greenhouse ships built-in Prometheus alerts for Clusters. When an alert fires, the team owning the affected cluster is paged. Each alert has a corresponding playbook with diagnosis and fix steps.

- [ClusterNotReady](./../../../operations/playbooks/cluster/cluster-not-ready) — fires when a cluster has not been ready for more than 15 minutes
- [ClusterTokenExpiry](./../../../operations/playbooks/cluster/cluster-token-expiry) — fires when the access token Greenhouse uses to connect to the cluster is about to expire. This alert only fires for clusters onboarded with a kubeconfig. Clusters using OIDC authentication do not use a bearer token and will never trigger this alert.
- [ClusterKubernetesVersionOutOfMaintenance](./../../../operations/playbooks/cluster/cluster-kubernetes-version-out-of-maintenance) — fires when the cluster is running a Kubernetes version that is no longer supported

## Next Steps

- [Cluster Onboarding](./../../../user-guides/cluster/onboarding)
- [Cluster Offboarding](./../../../user-guides/cluster/offboarding)
- [Using Metadata Labels and Expressions](./../../../user-guides/plugin/metadata-expressions)
