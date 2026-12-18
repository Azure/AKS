---
title: "Explore and troubleshoot AKS on bare metal with AKS desktop"
description: "Connect to AKS on bare metal clusters with AKS desktop v0.11.0 preview, explore Kubernetes resources, and keep existing network and access boundaries intact."
authors: [will-case]
tags: [aks-on-baremetal, developer, multi-cluster]
image: ./aks-desktop-bare-metal-map.png
draft: false
---

import YouTubeVideo from '@site/src/components/YouTubeVideo';

Your application runs on AKS on bare metal. A workload isn't healthy, and you need to understand what happened. Before investigating the application, you may need to establish a connection, find the right namespace, and gather context from several commands and resource views.

If you also work with AKS clusters in Azure, switching between environments adds another layer of context to keep track of. The application questions are familiar. Where is the workload running? Which resources belong to it? What needs attention?

AKS desktop brings your AKS on bare metal clusters alongside your other clusters in a familiar desktop experience. You can explore workloads, deploy an application into a Project, and begin troubleshooting with the AI Assistant. The benefit is not simply another way to connect. It is a shorter path from choosing a cluster to understanding your application.

<!-- truncate -->

> **Preview:** AKS on bare metal support requires AKS desktop v0.11.0 or later. Preview features are provided without a service-level agreement and aren't recommended for production workloads. Some capabilities might be limited or unsupported.

## Spend less time setting up the investigation

Connecting to a cluster is necessary, but it isn't the work you set out to do.

Without an integrated connection workflow, establishing access and inspecting the application can be separate tasks. You might start a local connection proxy in a terminal, keep it running, and then move to the tools you use to investigate workloads.

AKS desktop handles the local connection proxy when you open a saved AKS on bare metal cluster. You don't need to start it separately each time, and the Kubernetes API server doesn't need an inbound firewall port. Outbound connectivity is still required.

Your bare-metal clusters appear in **All Clusters** alongside your other clusters, giving you one place to choose the environment you need to investigate. This brings cluster access and visibility into the same desktop experience without changing where your workloads run.

![The cluster-level Map view in AKS desktop for an AKS on bare metal cluster, showing Kubernetes resources grouped by namespace.](./aks-desktop-bare-metal-map.png)

*Explore resources across namespaces in the cluster-level Map view.*

The change is in how you begin the work. Instead of making connection setup a separate task each time, you can select the cluster and move into the application context. AKS desktop isn't provisioning the hardware or creating the cluster. It helps you work with an existing online cluster.

## Move from cluster visibility to application context

A cluster view tells you what exists. Investigating an application means understanding which resources belong together and where to look next.

Start with the cluster to understand what is running, then open a Project to focus on the application and its resources.

[Projects](https://learn.microsoft.com/azure/aks/aks-desktop-projects) group application resources into a single view. You can deploy an application into a Project, inspect workloads and logs, and use the Map view to explore resource relationships. When something needs attention, the [AI Assistant](https://learn.microsoft.com/azure/aks/aks-desktop-deploy-ai-assistant) provides a starting point for investigating the workload.

For a developer responding to an unhealthy application, that means less work assembling the initial picture. You can move from the application view to its resources and logs, then begin an investigation with the relevant cluster context instead of starting with a description assembled from memory.

![The voting-bm Project overview on baremetal-1-aks-cluster, showing degraded status, nine healthy resources, two warnings, and the AI Assistant open beside the Project.](./aks-desktop-bare-metal-project.png)

*Focus on application health in the Project overview. This Project shows a degraded status and resource warnings, with the AI Assistant open to begin an investigation.*

That brings more of the workflow together: choose the cluster, explore the application, and begin understanding what is wrong. You can keep using kubectl and YAML alongside AKS desktop. It doesn't require you to abandon the tools or deployment practices you already use.

The goal isn't to promise that every investigation ends with an automatic fix. It is to make the first questions easier to answer and give you a more useful place to start. You still review the evidence and decide what to do next.

<!-- markdownlint-disable MD033 -->
<YouTubeVideo
  videoId="2zKa0Ec4CXo"
  title="Connect, deploy, and explore AKS on bare metal with AKS desktop"
/>
<!-- markdownlint-enable MD033 -->

[Watch the companion walkthrough on YouTube](https://youtu.be/2zKa0Ec4CXo).

## The same access boundaries still apply

AKS desktop uses your signed-in identity and respects the cluster's configured Azure and Kubernetes permissions. Connecting does not grant administrator access.

Available capabilities depend on the cluster and your permissions. This preview does not imply full feature parity with cloud AKS.

The simplified desktop workflow doesn't remove infrastructure requirements. Your cluster still needs the required outbound connectivity, and your identity needs permission both to connect and to perform the Kubernetes operations you want to use.

Review the [network requirements](https://learn.microsoft.com/azure/azure-arc/kubernetes/network-requirements), [authentication and access configuration](https://learn.microsoft.com/azure/azure-arc/kubernetes/cluster-connect#set-up-authentication), and [connection prerequisites](https://learn.microsoft.com/azure/azure-arc/kubernetes/cluster-connect#prerequisites) before trying the preview on a nonproduction cluster.

## Why this matters to me

What matters to me is making the location of a cluster less of a dividing line in everyday development work.

Running on your own hardware still comes with its own operational responsibilities. But developers shouldn't need to start from scratch with their tools just to inspect an application in a different environment.

In our [previous AKS desktop post](https://blog.aks.azure.com/2026/09/24/aks-desktop-ai-troubleshooting), we talked about shortening the path from seeing a problem to understanding what to do next. Bringing AKS on bare metal into that desktop experience extends the same goal to applications running on your own hardware.

With AKS desktop, you can bring AKS on bare metal into a familiar workflow for connecting, deploying, exploring, and beginning an investigation.

[Download AKS desktop](https://github.com/Azure/aks-desktop/releases) and follow the [AKS on bare metal walkthrough](https://aka.ms/aks/desktop/baremetal) to get started. [Tell us where the experience helps and where we should improve](https://github.com/Azure/aks-desktop/issues/new/choose).
