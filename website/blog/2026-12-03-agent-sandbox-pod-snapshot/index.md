---
title: "Run agents on AKS with Agent Sandbox cluster extension and Pod snapshot cluster extension (part II)"
date: 2026-12-03
description: "Run AI agents on AKS with the Agent Sandbox cluster extension and Pod snapshot cluster extension, using Kata v2 or ACI serverless to start and resume tasks."
authors: [amanda-wang, matt-boersma, alima-azamat]
tags: [agent, extensions, security]
draft: true
---

An agent needs an isolated place to run code, but your service also has to get that environment ready for each task. Restoring its saved process state helps you avoid repeating initialization.

This is Part II of **Agents on AKS**, a series on the infrastructure and tooling for running agents on Azure Kubernetes Service (AKS).

In [Part I](https://blog.aks.azure.com/2026/11/30/kata-v2), we covered how Kata v2 reduces memory overhead and speeds up guest startup for VM-isolated pods. This post builds on that foundation with the [Agent Sandbox cluster extension](https://aka.ms/aks/agent-sandbox) and [Pod snapshot cluster extension](https://aka.ms/aks/pod-snapshot). Both support Pod sandboxing with Kata v2 or Serverless sandboxes in Azure Container Instances (ACI).

<!-- truncate -->

## Manage agent execution environments

![Agent Sandbox cluster extension manages execution environments through Kubernetes. Choose Kata v2 on AKS nodes with Azure Blob snapshot storage, or ACI serverless execution with runtime-managed snapshot storage. Each extension installation supports one runtime.](./extensions-architecture.svg)

The hosted coding agent from [Part I](https://blog.aks.azure.com/2026/11/30/kata-v2) needs an environment to check out code, install dependencies, and run tests. Part I showed how Kata v2 reduces the overhead of creating that isolated environment. Managing its lifecycle and preserving initialized process state are the next steps.

The Agent Sandbox cluster extension builds on the open-source Kubernetes [agent-sandbox project](https://github.com/kubernetes-sigs/agent-sandbox). Define a `Sandbox` with your image, runtime, and resources, and its controller manages the backing pod. The runtime provides isolation.

The Pod snapshot cluster extension captures supported pod state so a replacement pod can resume its processes. Your application still decides when to capture state, shut down idle workloads, and resume work. Kata v2 snapshots use Azure Blob Storage, while ACI provisions and manages the snapshot storage account. 

Both extensions are in public preview. Evaluate them with test workloads, not production workloads, and review the runtime-specific requirements before provisioning resources.

## Choose an execution runtime

Both runtimes use the same `Sandbox` API. Once you've completed the setup for your chosen runtime, set `spec.podTemplate.spec.runtimeClassName` to `kata-vm-isolation-v2` for Kata v2 or `virtualnode2` for ACI serverless. This field selects the prepared runtime.

| Choice | Pod sandboxing with Kata v2 | Serverless sandboxes in ACI |
| --- | --- | --- |
| RuntimeClass | `kata-vm-isolation-v2` | `virtualnode2` |
| Execution | MicroVM-isolated pods on your AKS node pools | Serverless sandbox execution powered by ACI, orchestrated through AKS |
| Node management | You manage AKS node pools | ACI manages the underlying execution nodes |
| Compute model | Control bin packing on AKS nodes you already pay for | Serverless billing for allocated sandbox resources and run time |
| Snapshot storage | Azure Blob Storage with an access broker that uses workload identity | ACI runtime-managed snapshot storage |
| Snapshot selection for restore | Explicit: name a specific snapshot. Implicit: latest Ready snapshot with matching container identity in the same namespace | Explicit only: name a specific snapshot |
| Runtime setup and prerequisites | [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-kata) | [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-aci) |

> **Important:** Each extension installation supports only one runtime on an AKS cluster. Kata v2 and ACI serverless can't be used together in the same installation.

## Describe the execution environment

After preparing your chosen runtime and installing the Agent Sandbox cluster extension, define a `Sandbox` resource. This excerpt shows where to select the runtime; it isn't a complete deployment manifest.

```yaml
apiVersion: agents.x-k8s.io/v1beta1
kind: Sandbox
metadata:
  name: agent-sandbox
spec:
  podTemplate:
    spec:
      runtimeClassName: kata-vm-isolation-v2 # Or virtualnode2 for ACI serverless.
      # Container image and workload settings omitted.
```

Choose one RuntimeClass value. For complete manifests, deployment commands, and application-readiness checks, follow the Agent Sandbox cluster extension deployment guide for [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-kata) or [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-aci).

## Reduce startup delays with warm pools

An agent may need to execute generated code or use tools several times during a task. Each new environment takes time to launch processes, load libraries, and initialize tools. In an interactive workflow, you feel that delay while waiting for the agent's next action.

A warm pool keeps execution environments running before a session requests them. The agent gets a prepared environment without waiting for a new one to start. Use an application-specific readiness probe to check that initialization has finished and the environment can accept work.

The Agent Sandbox cluster extension uses three Kubernetes resources to manage the pool:

- `SandboxTemplate` defines the image, runtime, and workload settings.
- `SandboxWarmPool` keeps ready Sandboxes available.
- `SandboxClaim` requests a prepared Sandbox for one session.

When a session claims a Sandbox, the controller creates a replacement for the pool. You define the environments and request them through Kubernetes, without writing your own warm-pool controller.

Warm pools are optional and work without the Pod snapshot cluster extension. They prepare environments for new sessions, and those running environments still consume compute. To configure a template, pool, and claim, follow the warm-pool walkthrough for [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-kata#configure-a-warm-pool) or [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-aci#configure-a-warm-pool-1).

## Capture process state with the Pod snapshot cluster extension

A running agent process might hold initialized tools, task progress, or session context in memory. The Pod snapshot cluster extension captures supported runtime state and/or session context in memory so those processes can resume later.

After configuring snapshot storage and a policy, request a capture of the Sandbox's Ready backing pod with a `PodSnapshotManualTrigger` resource:

```yaml
apiVersion: podsnapshot.aks.azure.com/v1alpha1
kind: PodSnapshotManualTrigger
metadata:
  name: agent-checkpoint
  namespace: agent-demo
spec:
  targetPod: <sandbox-pod-name>
  policyName: <snapshot-policy-name>
```

Replace the placeholders with the name of the Sandbox's backing pod and an existing policy in `agent-demo`. The Pod snapshot cluster extension creates a `PodSnapshot` resource that records the captured state. Wait for the snapshot to become Ready before restoring from it.

Snapshot storage follows your runtime choice. For [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/pod-snapshot-cluster-extension?pivots=sandbox-kata), the node worker uploads captured state to Azure Blob Storage, using access granted by a broker with workload identity. For [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/pod-snapshot-cluster-extension?pivots=sandbox-aci), ACI handles snapshot execution and storage. Follow the walkthrough for your runtime to configure storage, create a policy, and capture state.

### What’s ready before a task starts or resumes
As [Part I explains](https://blog.aks.azure.com/2026/11/30/kata-v2#faster-sandbox-startup-with-kata-v2), Kata v2 can start a new sandbox VM from a preinitialized template. The guest kernel and Kata agent are ready, but your application still initializes. A warm pool keeps initialized environments running so a new session can claim one without waiting for pod startup. A pod snapshot preserves supported process state from an initialized pod so a later restore can resume those processes.

![Three optional shortcuts along a task's lifecycle: Kata v2 starts a sandbox VM from a preinitialized template, Agent Sandbox warmpool keeps a sandbox ready for a new session, and Pod snapshot saves process state to resume an existing task.](./kata-vm-template-agent-sandbox-warmpool-pod-snapshot.svg)

For example, a coding service could use Kata v2 with a preinitialized VM template when starting sandboxes for its warm pool. A new task claims a ready sandbox and runs its tests. If the task then pauses for review, the service can capture its process state and restore it later. None of these techniques requires the other two: the snapshot resumes that task, not a new task from the pool.

<!-- 
- The [Kata VM template from Part I](https://blog.aks.azure.com/2026/11/30/kata-v2#faster-sandbox-startup-with-kata-v2) prepares the guest kernel and Kata agent. Your application still initializes when a new environment starts.
- A warm pool keeps initialized environments running for new sessions, so requests don't wait for a new sandbox to start.
- A workload snapshot preserves supported process state from an initialized pod, so a later restore can resume those processes. -->

## Resume work from saved state

Restoring from a snapshot helps when a task pauses or when setting up its environment takes significant time. For example:

- Multi-step agent tasks can resume a captured worker's in-memory task progress.
- Interactive analysis environments can reuse initialized libraries and loaded in-memory datasets.
- Tool-execution environments can resume initialized processes instead of repeating runtime and tool setup.

To select a snapshot for restore, add this metadata to the pod template of a new `Sandbox`. The excerpt isn't a complete deployment manifest:

```yaml
spec:
  podTemplate:
    metadata:
      labels:
        podsnapshot.aks.azure.com/restore: "true"
      annotations:
        podsnapshot.aks.azure.com/restore-from: <snapshot-name>
```

The label requests restore, and the annotation names the snapshot. Use a Ready snapshot in the same namespace, with compatible image, runtime, and resource settings. For Kata v2, the source and destination VM SKUs must match exactly.

Authorize the identity that creates the replacement pod before requesting restore. For a Sandbox, that's the Agent Sandbox cluster extension controller. Explicit snapshot selection works with both runtimes.

Check external connections and service state after restore. Captured process memory doesn't guarantee those dependencies remain valid. Snapshots can also contain credentials or other sensitive data held in memory, so restrict access to snapshot storage and restore permissions. 

For complete restore manifests and authorization steps, follow the restore walkthrough for [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/pod-snapshot-cluster-extension?pivots=sandbox-kata#restore-an-agent-sandbox-workload) or [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/pod-snapshot-cluster-extension?pivots=sandbox-aci#restore-an-agent-sandbox-workload-1).

## Benchmark sandbox startup on AKS

The measurements below used version `0.1.0` of the upstream `agent-sandbox` project, installed from its Helm chart with default settings. They measure that deployment, not the managed Agent Sandbox cluster extension.

Tests ran on AKS `1.35.9` with the hyperscale control plane in West Central US, using five `Standard_E16s_v6` node VMs and the Kata v2 runtime (`kata-vm-isolation-v2`). Each claim was timed from `SandboxClaim` creation to the claim becoming Ready:

| Scenario | Measured result |
| --- | --- |
| Claim a ready Sandbox from a warm pool | p50: 56 ms; p99: 77 ms |
| Claim 100 Sandboxes at once from a warm pool of 100 | All claims Ready in 0.85-0.96 s across three runs |
| Cold start a new Kata microVM Sandbox | p50: 1.9 s; p95: 2.0 s |
| Sustain 15 claims per second for three minutes, all from warm Sandboxes | p99: 81 ms |

The test also fit 240 idle Sandboxes on one node VM. The node's configured 250-pod limit was the constraint, rather than CPU or memory. These tests didn't measure control-plane saturation.

Warm pools shortened the wait for claim readiness in this setup. These timings don't cover agent-task completion or snapshot restore, and they aren't latency guarantees.

## Next in Agents on AKS

Use the Agent Sandbox cluster extension to manage isolated environments and keep them ready with warm pools. Add the Pod snapshot cluster extension when tasks need to resume from saved process state instead of repeating initialization. Start with a representative test workload and follow the linked walkthroughs for your runtime. We're actively evolving both cluster extensions and welcome [feedback from early adopters](https://github.com/Azure/AKS/issues). Your experience with the Agent Sandbox cluster extension and Pod snapshot cluster extension previews will help shape future investments in workload isolation, performance, and support for agentic workloads.

At very high rates of sandbox creation and teardown, Kubernetes control-plane overhead can also affect responsiveness. Resource and status updates pass through the API server and are persisted in etcd, so API server request throughput and etcd write latency can become bottlenecks at high churn. In Part III of **Agents on AKS**, we'll explore [Agent Substrate](https://github.com/agent-substrate/substrate/blob/main/docs/concepts/architecture.md), which manages frequent agent activations separately from pod creation using reusable Kubernetes worker pods.
