---
title: "How to run agents on AKS with pod sandboxing using Kata v2 (part I)"
date: 2026-11-30
description: "Explore Kata v2 pod sandboxing on AKS for AI agents, with lower memory overhead, faster sandbox startup, and extensions to manage and resume agent sessions."
authors: [flora-taagen, ally-ford, amanda-wang]
tags: [agent, ai, security, performance, azure-linux]
draft: true
---
AI agents are moving beyond answering questions to carrying out tasks: investigating failures, modifying code, and running tests. As developers connect models to tools and code execution, the infrastructure must support more than inference. It must provide an execution environment with the right permissions, isolation, and lifecycle for each task.

Many microservice deployments run reviewed application code in long-lived replicas that serve multiple requests. A hosted coding agent introduces a different execution pattern: its actions depend on the task, and its workspace may run model-generated code, install dependencies, and retain files and in-memory state across multiple steps. Separate sessions need appropriate isolation, while bursts of new tasks create demand for environments that are ready quickly. These requirements aren't unique to agents, but they come together in building agentic systems.

This post opens **Agents on AKS**, a series exploring the infrastructure and tooling for agents that execute code and carry out multi-step tasks. We’ll examine how to isolate execution, prepare environments quickly, and manage their lifecycle and state. We start with Kata v2, using a hosted coding agent to illustrate the runtime requirements.

<!-- truncate -->

Building an AI assistant that can carry out tasks means thinking beyond model inference. When an agent writes and executes code, the execution environment becomes part of both the application's security model and the user experience.

Consider a hosted coding agent investigating a failing test. The service creates an isolated workspace where the agent can check out code, run tests, and propose a fix. Creating that workspace consumes time and memory, and as usage scales those costs directly affect responsiveness and cluster efficiency.

As we evolve pod sandboxing on Azure Kubernetes Service (AKS), we're looking closely at what it takes to make those workspaces isolated, efficient, and ready to use. Whether a service keeps workspaces running across multiple tasks or creates them on demand, sandbox startup time and resource consumption have a direct impact on the user experience.

<!-- truncate -->

This is the problem motivating our work on the Kata v2 runtime. We want less time and compute spent preparing sandboxes and more spent running applications, while preserving the VM-backed isolation that's increasingly important as AI agents execute potentially untrusted code.

## Keeping the isolation boundary, reducing the overhead

[Pod sandboxing on AKS](https://learn.microsoft.com/azure/aks/concepts-pod-sandboxing) uses Kata Containers to run each sandboxed pod in a lightweight microVM with its own guest kernel. Applications continue to use familiar Kubernetes deployment workflows, but the workload runs with a kernel that is isolated from both the host and other sandboxed pods.

Creating that isolated environment takes time and resources. Before a coding agent can execute generated code or run tests in its workspace, the host-side runtime must prepare the VM, boot the guest kernel, and initialize the Kata agent that manages containers inside the guest.

These costs fall into two categories: initialization work performed whenever a new sandbox is created, and resource overhead that persists throughout the sandbox lifecycle. Kata v2 improves both areas. New sandboxes can be created more quickly by starting from a preinitialized template instead of performing a full VM boot sequence, while a leaner runtime reduces the resources consumed by running sandboxes.

The runtime improvements build on the upstream Rust implementation. The new Rust-based runtime and deferred paging deliver 29% lower pod memory usage compared to the previous Golang implementation, leaving more node memory available for applications.

Configured [RuntimeClass memory overhead](https://learn.microsoft.com/azure/aks/considerations-pod-sandboxing#runtimeclass-memory-overhead) also drops from 600Mi to 32Mi. Kubernetes uses this setting to account for the resource overhead of the Kata VM and associated runtime components during scheduling. A smaller overhead allowance makes more cluster capacity available to workloads.

For agent platforms and hosted coding services, lower sandbox overhead means more node memory available for build tools, dependencies, test execution, and higher session density per node.

## Faster sandbox startup with Kata v2

Reducing steady-state overhead is only part of the equation. For services that frequently create new sandboxes, startup latency matters just as much.

Consider another developer submitting a task. Their coding session requires a separate workspace, but much of the guest initialization is identical to the workspace before it: booting the kernel, bringing up the Kata agent, and preparing the environment to run containers.

Kata v2 lets us prepare an empty guest once and use that baseline to create separate sandbox instances. Each workspace gets its own isolated VM without repeating the full guest boot path:

```text
Cold start:   Boot guest -> Initialize Kata agent -> Start application -> Ready
Template:     Restore prepared guest              -> Start application -> Ready
```

In our measurements, creating a sandbox from a preinitialized VM template delivered up to 42% lower startup latency compared to a standard Kata VM launch. For agentic workloads that create workspaces on demand, that translates directly into less time spent preparing the execution environment before work can begin. To create a template and use it for new sandboxed pods, follow the [setup guide](https://learn.microsoft.com/azure/aks/use-pod-sandboxing?pivots=kata-vm-isolation-v2-preview#create-sandboxed-pods-from-a-paused-preinitialized-template-vm-kata-vm-isolation-v2-preview).

This process prepares the guest environment, not the application itself. In our example, the workspace still requires repository checkout, dependency installation, and initialization of build and test tooling. Resuming a previously initialized coding session requires preserving and restoring application state. This is where the Agent Sandbox and Pod snapshot cluster extensions come in.

## Using Kata v2 runtime in the Agent Sandbox cluster extension and Pod snapshot cluster extension

The [Agent Sandbox cluster extension](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-kata), based on the open-source [agent-sandbox project](https://github.com/kubernetes-sigs/agent-sandbox), manages AI agent execution environments through a declarative Sandbox resource. You describe the container image, runtime, and resource requirements, and the extension controller creates and manages the sandbox pod. The [Pod snapshot cluster extension](https://learn.microsoft.com/azure/aks/pod-snapshot-cluster-extension?pivots=sandbox-kata) captures the runtime state of a sandboxed pod and stores it in Azure Blob storage. A new pod can then restore that state and resume processes quickly. For example, AI agents can resume a session with its in-memory context intact; an application with a costly initialization can start from a snapshotted warm state instead of cold-starting.

Both extensions support the Kata v2 runtime. The Agent Sandbox cluster extension runs each Sandbox with the Kata v2 runtime, so every agent gets its own VM-isolated pod. The Pod snapshot cluster extension captures and restores the state of those Kata v2 pods. Together, they combine VM-backed isolation with fast, memory-intact resumes.

## Looking forward

While Kata v2 improves memory efficiency and startup latency today, we're continuing to invest in the performance of sandboxed workloads.

One area of focus is Azure Disk integration with virtio-blk, which provides sandboxed workloads with a more direct storage path. We expect this to reduce I/O overhead and improve performance for operations such as reading source files, restoring dependencies, and writing build artifacts on Azure Disk volumes.

## Try the Kata v2 runtime (public preview)

To get started, follow the [Kata v2 preview setup and migration guidance](https://learn.microsoft.com/azure/aks/use-pod-sandboxing?pivots=kata-vm-isolation-v2-preview#use-kata-vm-isolation-v2-preview). Begin with a representative workload to validate storage, resource allocation, and runtime compatibility before expanding adoption across your environment.

We're actively evolving pod sandboxing in AKS and welcome [feedback from early adopters](https://github.com/Azure/AKS/issues). Your experience with the Kata v2 preview will help shape future investments in workload isolation, performance, and support for agentic workloads.

## Next in Agents on AKS

Kata v2 provides the runtime foundation for isolated execution. The [Agent Sandbox cluster extension ](https://github.com/Azure/AKS/pull/6121/aka.ms/aks/agent-sandbox)builds on that foundation with declarative execution-environment management. The [Pod snapshot cluster extension](https://github.com/Azure/AKS/pull/6121/aka.ms/aks/pod-snapshot) captures supported runtime state so processes can resume without repeating initialization.

Both extensions support the Kata v2 runtime. The Agent Sandbox cluster extension runs each Sandbox with the Kata v2 runtime, so every agent gets its own VM-isolated pod. The Pod snapshot cluster extension captures and restores the state of those Kata v2 pods. Together, they combine VM-backed isolation with fast, memory-intact resumes.

In the next Agents on AKS post, we’ll explore sandbox lifecycle management, pre-warmed environments, and snapshot restore, including the choice between Kata v2 on AKS nodes and serverless execution powered by Azure Container Instances.
