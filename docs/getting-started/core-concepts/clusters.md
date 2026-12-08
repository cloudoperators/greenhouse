---
title: "Clusters"
weight: 3
---

## What are Clusters?

In the context of Greenhouse a Cluster represents a Kubernetes cluster that is onboarded to Greenhouse. Onboarded in this context means that Greenhouse can handle the management of role-based access control ([RBAC](https://kubernetes.io/docs/reference/access-authn-authz/rbac/)) and the provisioning of operating tools (e.g. logging, monitoring, ingress etc.).
The Greenhouse dashboard provides an overview of all onboarded clusters. Throughout Greenhouse the reference to a Cluster is used to target it for configuration and deployments.

## Cluster access

Greenhouse supports three methods for connecting to remote clusters:

**Kubeconfig-based** — the user provides a kubeconfig in a Kubernetes Secret. Greenhouse uses it to create a [ServiceAccount](https://kubernetes.io/docs/concepts/security/service-accounts/) on the remote cluster and rotates its token automatically. See [Cluster Onboarding](./../../../user-guides/cluster/onboarding).

**OIDC-based** — the user provides only the remote cluster's CA certificate and API server URL. Greenhouse authenticates using a short-lived token issued by its own identity provider, with no long-lived credentials stored. Requires the Organization resource to have OIDC configured. This is the preferred method. See [Remote Cluster Connectivity with OIDC](./../../../user-guides/cluster/oidc_connectivity).

**Workload identity** — Greenhouse authenticates using the cloud provider identity of the pod running the operator, with no token storage or rotation at all. Requires the Greenhouse central cluster and the remote cluster to both be on a supported cloud provider, and the workload identity feature flag to be enabled. See [Enabling workload identity for a Cluster](./../../../reference/components/cluster#enabling-workload-identity-for-a-cluster) for configuration details.

## Cluster registry

Once a Cluster is onboarded to Greenhouse, a `ClusterKubeconfig` resource is generated for it based on the OIDC configuration of the Organization resource. The `ClusterKubeconfig` contains an OIDC-configured kubeconfig that Organization members can use to access the remote cluster with `kubectl` or other local tools. Members must first authenticate through the Organization's identity provider before using the kubeconfig.

What each member can do on the remote cluster is controlled separately by [Greenhouse Team RBAC](./../../../user-guides/team/rbac).

The `greenhousectl` CLI is provided by Greenhouse to make it convenient to download `ClusterKubeconfig` resources and switch between multiple cluster contexts locally. Download the latest binary from the Greenhouse [releases](https://github.com/cloudoperators/greenhouse/releases).

## Automatic cluster onboarding with shoot-grafter

If your clusters are managed by [Gardener](https://gardener.cloud/), you can use [shoot-grafter](https://github.com/cloudoperators/shoot-grafter) to automatically onboard Gardener Shoots as Greenhouse Clusters, without manual bootstrapping.

## Next Steps

- [Cluster Reference](./../../../reference/components/cluster)
- [Remote Cluster Connectivity with OIDC](./../../../user-guides/cluster/oidc_connectivity)
- [Organization Reference](./../../../reference/components/organization)
