# Faster GPU scale-out with Prepared Image Specification (PIS)

Bake the slow parts of a GPU node — the container image, the model weights, and
even a pinned GPU driver — into the node image once with the Azure Kubernetes
Service (AKS) Prepared Image Specification (PIS), so pods on new GPU nodes skip
image pulls and model downloads at scale-out.

Where the other GPU codelabs in this folder provision nodes and install drivers
at runtime, this one moves that work to image-build time. Each example is
self-contained and demonstrates one PIS capability on an NVIDIA H100 node pool.

For the official reference, see the AKS docs:
[Prepared Image Specification overview](https://learn.microsoft.com/azure/aks/prepared-image-specification-overview)
and [Create and manage a Prepared Image Specification](https://learn.microsoft.com/azure/aks/prepared-image-specification).

## What you'll build

```mermaid
flowchart LR
    PIS["PIS resource<br/>(image + scripts)"] -->|attach to pool| BAKE[AKS builds a prepared VHD once]
    BAKE --> N1[GPU node 1]
    BAKE --> N2[GPU node 2]
    BAKE --> N3[GPU node N]
    N1 -.->|no registry pull| READY[Pods start without pulling images]
    N2 -.-> READY
    N3 -.-> READY
```

## The three examples

| # | Example | What you bake | Why it matters |
|---|---|---|---|
| 1 | [Bake model weights](1-bake-model-weights.md) | A 15 GB Qwen2.5-7B checkpoint onto the node's local NVMe | No Hugging Face download at scale-out; pinned, reproducible weights (note: the first load still hydrates from storage slowly) |
| 2 | [Pre-cache a container image](2-precache-container-image.md) | The `vllm/vllm-openai` inference image | No registry pull at scale-out. On a managed OS disk, that's often the largest startup step you control |
| 3 | [Bake a custom GPU driver](3-custom-gpu-driver.md) | A pinned NVIDIA `595.91.07` driver | Pin an exact driver version that survives the AKS node bootstrap (unsupported configuration: you own the driver lifecycle) |

Each example is **independent once you've done the shared
[one-time setup](#one-time-setup)** below — run them in any order. If you're new
to PIS, start with Example 2: it's the simplest and has no customization script.

## Learning objectives

After these examples you'll be able to:

- Create a PIS resource and attach a version to a GPU node pool to trigger a bake.
- Bake large model weights into the node image to remove the Hugging Face
  download at scale-out, and weigh the first-load hydration trade-off against
  downloading from co-located storage.
- Pre-cache a large container image so GPU pods start without an image pull.
- Bake a pinned custom GPU driver that survives the AKS node bootstrap, and make
  the node schedulable with the NVIDIA GPU Operator (an unsupported configuration —
  you own the driver lifecycle).
- Recognize the PIS trade-off (one-time bake cost vs. repeated fast scale-out)
  and the H100 capacity/cost caveats.

## Time and cost

- **Time:** 45–60 minutes per example, most of it the one-time image bake
  (~25–45 minutes in our runs) plus GPU node boot.
- **Cost:** An H100 node pool is billed while it exists — `Standard_NC40ads_H100_v5`
  is an expensive SKU. **Delete the GPU pool the moment you finish validating an
  example.** The prepared image is built **per node pool**, and the bake runs on a
  temporary builder VM of the pool's own SKU — so it needs **one extra H100 of
  quota** and is billed for the whole bake.
- **Autoscaling:** while a PIS-backed pool is being created, the cluster autoscaler
  may hold off scaling other pools until the bake finishes. Run this codelab in a
  cluster without autoscaled production workloads.

## Prerequisites

- An Azure subscription with `az login` completed and permission to create AKS
  clusters, node pools, and resource groups.
- Permission to create role assignments on the PIS resource (Owner, or
  User Access Administrator / Role Based Access Control Administrator at that
  scope) — the Reader grant below needs `Microsoft.Authorization/roleAssignments/write`,
  which plain Contributor lacks. If you can't grant roles yourself, have an
  administrator run the grant step — or create the PIS in the cluster's **node
  resource group** (`MC_…`), where the cluster identity already has read access, so
  the explicit Reader grant isn't needed.
- An AKS cluster on a supported Kubernetes version (validated on 1.35.6).
- Azure CLI ≥ 2.85.0 and the `aks-preview` extension ≥ 21.0.0b5.
- The `AKSPreparedImageSpecificationPreview` feature flag registered in your
  subscription (see [the shared setup](#one-time-setup)). (The managed GPU stack
  used in Examples 1–2 is GA — no feature flag needed.)
- **H100 quota *and* capacity** in your target region.
- `kubectl` and `jq` (Examples 1 and 3 build the customization-scripts payload
  with `jq`); and, for Example 3, Helm 3.

## One-time setup

These steps are shared by all three examples. Run them once. **Run every command
in these examples from this codelab's directory** — the examples reference the
customization scripts with relative paths (`scripts/…`).

```bash
# 0. Get the codelab files and work from this directory (clone, or if you already
#    have the repo, just cd into it). The relative paths below depend on this.
git clone --depth 1 https://github.com/Azure/AKS.git
cd AKS/examples/end-to-end-AI-codelabs/prepared-image-specification-gpu-scaleout

# 1. Environment used throughout. Set SUB FIRST so the preview is registered in
#    the SAME subscription the cluster and PIS resources are created in.
export SUB=<your-subscription-id>
export RG=pis-gpu-codelab
export LOC=westeurope            # a region with H100 quota AND capacity
export ZONE=3
export CLUSTER=pis-gpu-codelab
export GPU_SKU=Standard_NC40ads_H100_v5

# 2. CLI + preview extension
az extension add --name aks-preview        # or: az extension update --name aks-preview
az --version                               # confirm az >= 2.85.0

# 3. Register the PIS preview feature in $SUB.
#    (The managed GPU stack used in Examples 1-2 is GA — no feature flag.)
az feature register --subscription $SUB --namespace Microsoft.ContainerService \
  --name AKSPreparedImageSpecificationPreview
# wait until "state" == "Registered":
az feature show --subscription $SUB --namespace Microsoft.ContainerService \
  --name AKSPreparedImageSpecificationPreview --query properties.state -o tsv
# then refresh the resource provider so the newly-registered feature takes effect
# (required by the Learn how-to; a first-time PIS subscription can reject later PIS
# calls without it):
az provider register --subscription $SUB --namespace Microsoft.ContainerService

# 4. Resource group
az group create -n $RG -l $LOC --subscription $SUB

# 5. Cluster with a CPU system pool (AKS picks a default Kubernetes version and
#    VM size for you; pass --kubernetes-version / --node-vm-size to pin them)
az aks create -g $RG -n $CLUSTER --subscription $SUB --location $LOC \
  --node-count 3 --nodepool-name system --network-plugin azure

az aks get-credentials -g $RG -n $CLUSTER --subscription $SUB --overwrite-existing
```

### The PIS read-permission grant

Attaching a PIS to a node pool fails with `ResourceMissingPermissionError` unless
the cluster identity has Reader on the PIS resource. This is separate from
any bake identity. After you create a PIS (in each example), grant it:

```bash
CP_PRINCIPAL=$(az aks show -g $RG -n $CLUSTER --subscription $SUB \
  --query identity.principalId -o tsv)
PIS_ID=$(az aks prepared-image-specification show -g $RG --name <pis-name> \
  --subscription $SUB --query id -o tsv)
az role assignment create --assignee-object-id "$CP_PRINCIPAL" \
  --assignee-principal-type ServicePrincipal --role Reader --scope "$PIS_ID"
```

## How PIS works (30-second version)

1. You create a PIS resource that lists container images to cache and/or
   customization scripts to run.
2. You attach a PIS version to a node pool. AKS spins up a temporary **build
   VM**, runs your scripts, caches your images, and snapshots a **prepared VHD**.
3. Every node in that pool — now and on every scale-out — boots from the prepared
   VHD, skipping the pull/download/install work.

PIS versions are immutable. To change an image or script, create a new
version and point the pool at it. Updating tags on the PIS resource does not
change a version's contents.

> **When is PIS worth it?** When a pool scales out repeatedly. The bake is a
> one-time front-loaded cost (~25–45 min); the payoff is every node that boots
> from the result. For a pool that never scales, the bake can cost more than it
> saves.

For the full feature reference — all supported customizations, limitations, and
the complete CLI surface — see
[Prepared Image Specification in AKS](https://learn.microsoft.com/azure/aks/prepared-image-specification-overview)
and [Create and manage a PIS](https://learn.microsoft.com/azure/aks/prepared-image-specification).

## Clean up

```bash
# Removes the cluster, all GPU pools, PIS resources, and prepared images.
# Target $SUB explicitly so you don't rely on (or accidentally hit) a different
# CLI default subscription.
az group delete -n $RG --subscription $SUB --yes --no-wait
```

## Validation status

Every command and number in these examples was executed end-to-end on
`Standard_NC40ads_H100_v5` (1× H100 NVL 94 GB) in `westeurope` zone 3, AKS
Kubernetes 1.35.6 (Example 3 also validates a 1.36.5 → 1.37.1 upgrade), node image `AKSUbuntu-2404gen2containerd` /
kernel `6.8.0-1073-azure` / containerd 2.3.7, `aks-preview` with the PIS command
group. See each example's own Validation status section for its measured
timings.
