---
title: "Run agents on AKS with Agent Sandbox cluster extension and Pod snapshot cluster extension (part II)"
date: 2026-12-03
description: "Run AI agents on AKS with the Agent Sandbox cluster extension and Pod snapshot cluster extension, using Kata v2 or ACI serverless to start and resume tasks."
authors: [amanda-wang, matt-boersma, alima-azamat]
tags: [agent, extensions, security]
draft: true
---

When a coding agent takes a new task, you want a sandbox with its tools already running. When that task pauses for review, you want to resume the same work without starting over.

In [Part I of **Agents on AKS**](../2026-11-30-kata-v2/index.md), we looked at how Kata v2 starts isolated pods on Azure Kubernetes Service (AKS). In Part II, we'll use the [Agent Sandbox cluster extension](https://aka.ms/aks/agent-sandbox) to keep sandboxes ready for new sessions and the [Pod snapshot cluster extension](https://aka.ms/aks/pod-snapshot) to save and restore work in progress.

<!-- truncate -->

## Manage agent execution environments

The two extensions work independently or together:

- **Agent Sandbox** manages the environment. Define a `Sandbox` with your container image, runtime, and resources. The controller manages its backing pod, and the runtime isolates it. The extension builds on the open-source Kubernetes [agent-sandbox project](https://github.com/kubernetes-sigs/agent-sandbox).
- **Pod snapshot** saves supported process state so a replacement pod can resume the workload. It also works with supported pods that aren't managed by Agent Sandbox. Your application decides when to save, stop, and resume work.

![Agent Sandbox manages sandbox pods; Pod snapshot saves and restores their state. The pods run either on AKS nodes with Kata v2 and Azure Blob Storage or on Azure Container Instances with service-managed snapshot storage.](./extensions-architecture.svg)

Both extensions are in public preview. Evaluate them with test workloads, not production workloads, and review the runtime-specific requirements before provisioning resources.

## Choose an execution runtime

Choose where the agent's code runs: in a Kata v2 microVM on your AKS nodes or in a serverless sandbox in Azure Container Instances (ACI). Each extension installation supports one runtime. If you use both extensions together, configure them for the same runtime.

| Choice | Pod sandboxing with Kata v2 | Serverless sandboxes in ACI |
| --- | --- | --- |
| RuntimeClass | `kata-vm-isolation-v2` | `virtualnode2` |
| Execution | MicroVM-isolated pods on your AKS node pools | Serverless sandbox execution powered by ACI, orchestrated through AKS |
| Node management | You manage AKS node pools | ACI manages the underlying execution nodes |
| Compute model | Control bin packing on AKS nodes you already pay for | Serverless billing for allocated sandbox resources and run time |
| Snapshot storage | Azure Blob Storage with an access broker that uses workload identity | ACI runtime-managed snapshot storage |
| Snapshot selection | Name a snapshot or select the latest matching Ready snapshot | Name a snapshot |
| Runtime setup and prerequisites | [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-kata) | [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-aci) |

> **Important:** Each extension installation supports only one runtime on an AKS cluster. Kata v2 and ACI serverless can't be used together in the same installation.

## Describe the execution environment

After setting up the runtime and installing the Agent Sandbox cluster extension, define a `Sandbox`. Both runtimes use the same API. The `runtimeClassName` field selects the runtime you've prepared; it doesn't provision the infrastructure. This excerpt shows just that part of the manifest:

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

Use the setup guide in the table for the complete manifest and steps to verify your first sandbox.

### What's ready when a task starts or resumes

![Kata v2 prepares the guest VM, an Agent Sandbox warm pool keeps initialized sandboxes available for new sessions, and a pod snapshot lets a replacement pod resume saved processes.](./kata-vm-template-agent-sandbox-warmpool-pod-snapshot.svg)

The [Kata v2 VM template from Part I](../2026-11-30-kata-v2/index.md#faster-sandbox-startup-with-kata-v2) prepares the guest kernel and Kata agent. Your application still has to start. A **warm pool** moves that startup ahead of the request: the next coding session claims a sandbox with its tools already running. A **pod snapshot** solves a different problem: if a test run pauses for review, a replacement pod can resume the saved processes.

Use the techniques separately or together. For example, a Kata-backed pool can serve new sessions while Pod snapshot preserves an individual session's progress. The preview doesn't support cloning one snapshot into multiple independent sandboxes to fill a pool.

## Reduce startup delays with warm pools

If new sessions often wait for tools to initialize, configure a warm pool. Use an application-specific readiness probe so a sandbox reports Ready only when it can accept work. The Agent Sandbox cluster extension uses three resources in the same namespace:

- `SandboxTemplate` defines the image, runtime, and workload settings.
- `SandboxWarmPool` keeps ready Sandboxes available.
- `SandboxClaim` requests a prepared Sandbox for one session.

When a session claims a Sandbox, the controller creates a replacement for the pool. You define the environments and request them through Kubernetes, without writing your own warm-pool controller.

Warm pools are optional and work without the Pod snapshot cluster extension. They prepare environments for new sessions, and those running environments still consume compute. To configure a template, pool, and claim, follow the warm-pool walkthrough for [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-kata#configure-a-warm-pool) or [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/agent-sandbox-cluster-extension?pivots=sandbox-aci#configure-a-warm-pool-1).

## Capture process state with the Pod snapshot cluster extension

Suppose your coding agent is waiting for a reviewer. Before shutting down its sandbox, save the running processes so the task can continue from that point.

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

Replace `targetPod` with the actual backing pod's name and `policyName` with an existing policy in `agent-demo`. The resulting `PodSnapshot` resource tracks the capture; the runtime stores the snapshot data separately. Wait until the snapshot is Ready before shutting down the source workload. Keep the snapshot and its storage for restore.

Snapshot storage follows your runtime choice. For [Pod sandboxing with Kata v2](https://learn.microsoft.com/azure/aks/pod-snapshot-cluster-extension?pivots=sandbox-kata), the node worker uploads captured state to Azure Blob Storage, using access granted by a broker with workload identity. For [Serverless sandboxes in Azure Container Instances](https://learn.microsoft.com/azure/aks/pod-snapshot-cluster-extension?pivots=sandbox-aci), ACI handles snapshot execution and storage. Follow the walkthrough for your runtime to configure storage, create a policy, and capture state.

## Resume work from saved state

When the reviewer approves the next step, authorize the Agent Sandbox controller to restore the saved snapshot. The controller needs that permission because it creates the replacement pod. To request a specific Ready snapshot on either runtime, add this metadata to the pod template of a new `Sandbox` in the same namespace:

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

On Kata v2, you can instead keep the restore label and omit the annotation. The extension selects the most recently Ready snapshot in the same namespace with matching container identity. ACI requires the snapshot name.

Verify that the task resumed: check an in-memory progress marker you recorded before capture. A Ready pod alone doesn't prove the saved processes resumed. Recheck external connections and service state, which may have changed while the task was paused. Restrict access to snapshot storage and restore permissions because process memory can contain credentials.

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

Start with one representative test workload. If new sessions spend too long waiting for tools, measure claim readiness with and without a warm pool. If paused tasks repeat expensive setup, capture a snapshot and verify that the replacement pod resumes the saved work. We welcome [feedback on either preview](https://github.com/Azure/AKS/issues).

At very high rates of sandbox creation and teardown, Kubernetes control-plane overhead can also affect responsiveness. Resource and status updates pass through the API server and are persisted in etcd, so API server request throughput and etcd write latency can become bottlenecks at high churn. In Part III of **Agents on AKS**, we'll explore [Agent Substrate](https://github.com/agent-substrate/substrate/blob/main/docs/concepts/architecture.md), which manages frequent agent activations separately from pod creation using reusable Kubernetes worker pods.
