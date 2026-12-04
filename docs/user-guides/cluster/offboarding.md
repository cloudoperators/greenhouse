---
title: "Cluster offboarding"
linkTitle: "Offboarding"
weight: 3
description: >
  Offboarding an existing Kubernetes cluster in Greenhouse.
---

## Content Overview

- [Prerequisites](#prerequisites)
- [Offboarding](#offboarding)
- [Troubleshooting](#troubleshooting)

This guide describes how to offboard an existing Kubernetes cluster in your Greenhouse organization.

While all members of an organization can see existing clusters, their management requires `org-admin` or
`cluster-admin` privileges. See [RBAC within the Organization namespace](./../../../reference/components/organization/#role-based-access-control-within-the-organization-namespace) for details.

{{< hint info >}}
The UI is currently in development. For now this guide describes the offboarding workflow via command line.
{{< /hint >}}

### Prerequisites

Offboarding a `Cluster` requires access to the `greenhouse` cluster — the cluster where Greenhouse is installed. You need `organization-admin` or `cluster-admin` privileges to delete a `Cluster` resource.


## Offboarding

To offboard a `Cluster`, run:

```shell
kubectl --namespace=<greenhouse-organization-name> delete cluster <cluster-name>
```

Alternatively, offboarding can be triggered by deleting the cluster `Secret` directly:

```shell
kubectl --namespace=<greenhouse-organization-name> delete secret <cluster-name>
```

| :exclamation: Deleting the `Cluster` resource automatically uninstalls any deployed plugins as part of the cleanup process. |
|-----------------------------------------------------------------------------------------------------------------------------|

> **Note:** To retain Helm releases and RBAC resources on the remote cluster after deletion, annotate the Cluster with `greenhouse.sap/plugin-deletion=Retain` before deleting. See [Controlling deletion behavior](./../../../reference/components/cluster#controlling-deletion-behavior-with-greenhousesapplugin-deletion) for details.

## Troubleshooting

If the cluster deletion has failed, you can troubleshoot the issue by inspecting the following:

1. `Cluster` resource status conditions, specifically the `KubeConfigValid` condition.
2. Status conditions of the `Plugin` resources associated with the `Cluster` resource. There will be a clear indication of the issue in the `HelmReleaseDeployed` condition (set to `false` when Helm reconciliation fails).
