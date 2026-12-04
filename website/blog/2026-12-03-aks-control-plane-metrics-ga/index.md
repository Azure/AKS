---
title: "AKS control plane metrics with managed Prometheus are GA"
date: 2026-12-03
description: "AKS control plane metrics are GA. Get deeper visibility into control plane health with managed Prometheus, Grafana dashboards, and troubleshooting guidance."
authors: [reshmi-mangalore, david-kydd]
tags: [monitoring, observability, azure-monitor, grafana]
---

**[Control plane metrics for Azure Kubernetes Service (AKS)](https://learn.microsoft.com/azure/aks/control-plane-metrics-monitor) are now generally available** through [Azure Monitor managed service for Prometheus](https://learn.microsoft.com/azure/azure-monitor/metrics/prometheus-metrics-overview). Get a clearer view of how your control plane responds as workloads grow and cluster activity changes.

If you enabled control plane metrics during preview, metrics continue to flow with no action required.

<!-- truncate -->

## Managed shouldn't mean invisible

AKS manages control plane patching, availability, and infrastructure health. Your team still needs to understand how the cluster is behaving, especially when deployments slow down or requests time out. Workload and node metrics alone don't tell the whole story.

Control plane metrics help close that visibility gap. They bring signals from AKS-managed components into your Azure Monitor workspace, where you can explore them with [PromQL and Grafana](https://learn.microsoft.com/azure/aks/control-plane-metrics-monitor#query-control-plane-metrics) alongside your cluster metrics.

## A focused starting point

You don't have to start by deciding which metrics to collect. After you enable control plane metrics, API server and etcd metrics are collected by default. The [minimal ingestion profile](https://learn.microsoft.com/azure/azure-monitor/containers/prometheus-metrics-scrape-configuration-minimal) retains a curated set of metrics used by the default dashboards, recording rules, and alerts.

When you need more visibility, optionally enable collection for kube-scheduler, kube-controller-manager, Cluster Autoscaler, and node auto-provisioning, depending on your cluster configuration. The [customization documentation](https://learn.microsoft.com/azure/aks/control-plane-metrics-monitor#customize-control-plane-metrics) covers targets and ingestion settings.

The [default Grafana dashboards](https://learn.microsoft.com/azure/azure-monitor/visualize/grafana-kubernetes) give you a starting view without building your own panels:

[![API server Grafana dashboard in the Azure portal showing health status, request volume, latency, and flow control metrics](./api-server-grafana-dashboard.png)](./api-server-grafana-dashboard.png)

*API server Grafana dashboard. Select the image to view it full size.*

## Try it on your cluster

Follow [Monitor AKS control plane metrics](https://learn.microsoft.com/azure/aks/control-plane-metrics-monitor) for enablement, prerequisites, and limitations. If you're new to managed Prometheus, start with [Enable monitoring for AKS clusters](https://learn.microsoft.com/azure/azure-monitor/containers/kubernetes-monitoring-enable).

Explore the [default Grafana dashboards in the Azure portal](https://learn.microsoft.com/azure/azure-monitor/visualize/grafana-kubernetes), or [connect Azure Managed Grafana](https://learn.microsoft.com/azure/managed-grafana/how-to-connect-azure-monitor-workspace) and import the [API server](https://grafana.com/grafana/dashboards/20331-kubernetes-api-server/) and [etcd](https://grafana.com/grafana/dashboards/20330-kubernetes-etcd/) templates. For diagnosis and mitigation, use the [API server and etcd troubleshooting guide](https://learn.microsoft.com/troubleshoot/azure/azure-kubernetes/create-upgrade-delete/troubleshoot-apiserver-etcd).
