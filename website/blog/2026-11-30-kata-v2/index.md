---
title: "Agents on AKS, part I: Isolated execution with Kata v2"
date: 2026-11-30
description: "Explore isolated agent execution on AKS with Kata v2 pod sandboxing, lower memory overhead, and faster guest startup in part I of the Agents on AKS series."
authors: [flora-taagen, ally-ford, amanda-wang, shashank-barsin]
tags: [agent, ai, security, performance, azure-linux]
draft: true
---
AI agents are moving beyond answering questions to carrying out tasks: investigating service failures, reconciling records, analyzing data, and modifying code. As developers connect models to tools and code execution, the infrastructure must support more than inference. It must provide an execution environment with the isolation, lifecycle management, and access controls your organization requires.

Many microservice deployments run reviewed application code in long-lived replicas that serve multiple requests. A hosted coding agent introduces a different execution pattern: its actions depend on the task, and its workspace may run model-generated code, install dependencies, and retain files and in-memory state across multiple steps. Separate sessions need appropriate isolation, while bursts of new tasks create demand for environments that are ready quickly. These requirements aren't unique to agents, but they come together in building agentic systems.

This post opens **Agents on AKS**, a series about connecting agent applications to isolated compute on Azure Kubernetes Service (AKS). We'll work through the pieces: sandbox isolation, environment management, efficient execution at scale, and portable agent definitions and sessions. We'll also look at how an agent application runtime brings those concerns together. Part I focuses on VM-isolated execution with Kata v2, using a hosted coding agent to show why memory overhead and guest startup time matter.

<!-- truncate -->

## Where this matters for your business

Software development is one example. The same execution needs show up wherever an agent uses tools or runs code to complete work:

- **Customer service:** Gather account history, run diagnostics, and prepare a resolution for review, helping teams resolve cases with fewer handoffs.
- **Finance operations:** Run reconciliation scripts, investigate mismatched invoices, and prepare an exception report, helping reviewers focus on discrepancies rather than manual matching.
- **Business analysis:** Execute queries and analysis code against approved datasets to explain changes in sales, inventory, or demand, shortening the path from a question to a decision.
- **IT operations:** Collect diagnostic evidence, test a proposed fix in an isolated environment, and prepare a remediation plan for approval, helping teams investigate incidents faster.

These workflows may wait for a person, a tool, or more data before continuing. Isolation helps separate execution environments, fast startup reduces waiting, and saved state helps work resume without repeating setup. Applications still need to enforce data access, approvals, and audit requirements.

## How the series fits together

Each installment addresses a different part of running an agent:

- **Isolate code execution.** Pod sandboxing with Kata v2 gives each sandboxed pod its own guest kernel, with lower memory overhead and faster guest startup.
- **Manage execution environments.** The [Agent Sandbox cluster extension](https://aka.ms/aks/agent-sandbox) manages sandboxes and optional warm pools. The [Pod snapshot cluster extension](https://aka.ms/aks/pod-snapshot) suspends and restores from pod memory.
- **Handle frequent activations.** [Agent Substrate](https://github.com/agent-substrate/substrate) separates agent activation from pod provisioning, resuming agents onto reusable worker pods.
- **Define agents and manage sessions/tasks.** [Agent Suite](https://github.com/agent-primitives/suite) packages instructions and tool dependencies. [Agent Sessions](https://github.com/agent-primitives/sessions) provides a common lifecycle contract with pluggable execution backends.

![Running agents on AKS: applications use Agent Suite for packaging and Agent Sessions to manage sessions/tasks. The Agent Sandbox cluster extension manages one pod per sandbox, with optional process-state capture through the Pod snapshot cluster extension and a choice of Kata v2 using Cloud Hypervisor microVMs on AKS nodes or ACI serverless. Agent Substrate resumes saved agent state on a reusable worker pool.](./agents-on-aks-series.jpg)

Agent Substrate, Agent Suite, and Agent Sessions are open-source projects, not AKS-managed features. Agent Suite and Agent Sessions are still pre-1.0 (v0.x). Refer to each project's documentation for support and compatibility guidance.

We start with a hosted coding agent that needs an isolated environment to check out code, run tests, and propose a fix. With a preinitialized template, Kata v2 reduces sandbox startup time and memory overhead while preserving VM-backed isolation, leaving more resources for the task itself.

## Keeping the isolation boundary, reducing the overhead

[Pod sandboxing on AKS](https://learn.microsoft.com/azure/aks/concepts-pod-sandboxing) uses Kata Containers to run each sandboxed pod in a lightweight microVM with its own guest kernel. Applications continue to use familiar Kubernetes deployment workflows, but the workload runs with a kernel that is isolated from both the host and other sandboxed pods.

Creating that isolated environment takes time and resources. Before a coding agent can execute generated code or run tests in its workspace, the host-side runtime must prepare the VM, boot the guest kernel, and initialize the Kata agent that manages containers inside the guest.

These costs fall into two categories: initialization work performed whenever a new sandbox is created, and resource overhead that persists throughout the sandbox lifecycle. Kata v2 improves both areas. New sandboxes can be created more quickly by starting from a preinitialized template instead of performing a full VM boot sequence, while a leaner runtime reduces the resources consumed by running sandboxes.

The runtime improvements build on the upstream Rust implementation. Deferred paging delays populating guest-memory pages until they’re needed, rather than eagerly loading the entire snapshot at startup. In testing with a representative workload, the new Rust-based runtime and deferred paging deliver 29% lower pod memory usage compared to the previous Golang implementation, leaving more node memory available for applications.

Configured [RuntimeClass memory overhead](https://learn.microsoft.com/azure/aks/considerations-pod-sandboxing#runtimeclass-memory-overhead) also drops from 600Mi to 32Mi. Kubernetes uses this setting to account for the resource overhead of the Kata VM and associated runtime components during scheduling. A smaller overhead allowance makes more cluster capacity available to workloads.

For agent platforms and hosted coding services, lower sandbox overhead means more node memory available for build tools, dependencies, test execution, and higher session density per node.

## Faster sandbox startup with Kata v2

Reducing steady-state overhead is only part of the equation. For services that frequently create new sandboxes, startup latency matters just as much.

Consider another developer submitting a task. Their coding session requires a separate workspace, but much of the guest initialization is identical to the workspace before it: booting the kernel, bringing up the Kata agent, and preparing the environment to run containers.

Kata v2 lets you prepare an empty guest once and use that baseline to create separate sandbox instances. Each workspace gets its own isolated VM without repeating the full guest boot path:

```text
Cold start:   Boot guest -> Initialize Kata agent -> Start application -> Ready
Template:     Restore prepared guest              -> Start application -> Ready
```

In our end-to-end pod startup measurements with a representative workload, including Kubernetes control-plane time, Kata v2 with a preinitialized template delivered approximately 42% lower startup latency compared with a standard Kata VM launch. For agentic workloads that create workspaces on demand, that translates directly into less time spent preparing the execution environment before work can begin.

In the current preview, templates must be initialized on each node, and templated pods use a fixed 2-GiB, 2-vCPU guest regardless of pod limits, a sizing trade-off to consider when planning density for small sandboxes. Follow the [setup guide](https://learn.microsoft.com/azure/aks/use-pod-sandboxing?pivots=kata-vm-isolation-v2-preview#create-sandboxed-pods-from-a-paused-preinitialized-template-vm-kata-vm-isolation-v2-preview) to get started.

This process prepares the guest environment, not the application itself. In our example, the workspace still requires repository checkout, dependency installation, and initialization of build and test tooling. Resuming a previously initialized coding session requires preserving and restoring application state.

## Future improvements

While Kata v2 improves memory efficiency and startup latency today, we're continuing to invest in the performance of sandboxed workloads.

One area of focus is Azure Disk integration, which provides sandboxed workloads with a more direct storage path. We expect this to reduce I/O overhead and improve performance for operations such as reading source files, restoring dependencies, and writing build artifacts on Azure Disk volumes.

## Try the Kata v2 runtime (public preview)

To get started, follow the [Kata v2 preview setup and migration guidance](https://learn.microsoft.com/azure/aks/use-pod-sandboxing?pivots=kata-vm-isolation-v2-preview#use-kata-vm-isolation-v2-preview). The preview requires:

- Registration of `KataVMIsolationV2Preview`
- A new Azure Linux node pool. Existing node pools can’t be converted.
- Node image version `202611.13.0` or later. Availability varies by region as the image rolls out. Track availability using the [AKS Release Tracker](https://releases.aks.azure.com/AzureLinux).

Begin with a representative workload to validate storage, resource allocation, and runtime compatibility before expanding adoption across your environment.

We're actively evolving pod sandboxing in AKS and welcome [feedback from early adopters](https://github.com/Azure/AKS/issues). Your experience with the Kata v2 preview will help shape future investments in workload isolation, performance, and support for agentic workloads.

## Next in Agents on AKS

In the next Agents on AKS post, we’ll explore sandbox lifecycle management and warm pools with the [Agent Sandbox cluster extension](https://aka.ms/aks/agent-sandbox), and state capture and restore with the [Pod snapshot cluster extension](https://aka.ms/aks/pod-snapshot). We’ll also cover the choice between Kata v2 on AKS nodes and serverless execution powered by Azure Container Instances.
