# Example 1: Bake model weights into the node image

**Goal:** Bake a 15 GB model checkpoint into the node image so every node has the
weights on local disk at boot — no Hugging Face download at scale-out and a
pinned, reproducible copy. **Time:** ~50 min (mostly the one-time bake).

Complete the [shared one-time setup](README.md#one-time-setup) first.

## The storage gotcha (where the baked weights live)

A GPU node has more than one disk, and they differ in size and role:

| Device | Role |
|---|---|
| CacheDisk | hosts an **ephemeral** OS disk when the disk fits — only ~322 GB on this SKU |
| Local NVMe | `Standard_NC40ads_H100_v5` ships ~3.5 TB; hosts an ephemeral OS disk too large for the cache |

(A *managed* OS disk is a third option — remote storage, not local — and is slower
for large reads; this example uses an **ephemeral** OS disk.)

**Placing the OS disk on NVMe is about *capacity*, not speed.** For *this* example's
payload — ~15 GB of weights plus the ~9.7 GB vLLM image — everything fits
comfortably in the ~322 GB cache disk, so NVMe placement isn't strictly required
here. It matters once your baked content plus cached images **outgrow the cache
disk** (larger models, multiple big images); then you size the OS disk past the
cache to force NVMe placement. This example sizes it to 400 GB mainly to
**demonstrate** that path. Either way it does not make the first read fast:
regardless of device, files baked into a prepared image are *fetched from storage
the first time they're read*, so expect a slow initial load on every fresh node
(quantified in [§5](#5-serve-the-baked-model-no-model-download)). Once a node has
read the weights, they're local and subsequent reads are fast.

**On this SKU:** `Standard_NC40ads_H100_v5` advertises `NvmeDisk` in its supported
ephemeral-OS-disk placements. So if you ask for an **Ephemeral OS disk larger than
the cache disk**, AKS places the *entire OS disk* — and the baked weights with it —
on the NVMe automatically. **No mount script, no `fstab` edits.**

An Ephemeral OS disk is local and not persisted: its contents are re-created from
the prepared VHD on every boot (that's exactly what you want here — the baked
weights reappear on each node), but anything written at runtime is lost on
reimage/deallocate. For read-only baked weights this is ideal.

> This differs from some earlier GPU SKUs (e.g. `NC24ads_A100_v4`) that do not
> advertise `NvmeDisk`. On those, a large Ephemeral OS disk is rejected and you
> must mount the NVMe (`/dev/nvme0n1`) explicitly in a boot-time script. Check
> your SKU's placements and its cache size before choosing the OS-disk size:
>
> ```bash
> az vm list-skus -l $LOC --subscription $SUB --size $GPU_SKU \
>   --query "[0].capabilities[?name=='SupportedEphemeralOSDiskPlacements' || name=='CachedDiskBytes']"
> ```
>
> You need `NvmeDisk` in the placements, and an OS-disk size **larger than
> `CachedDiskBytes`** (and the temp disk) to force NVMe placement. On
> `NC40ads_H100_v5` the cache is ~322 GB, so this codelab uses 400 GB — size
> above *your* SKU's reported cache, don't assume 400 GB is enough.

## 1. The customization script

[`scripts/customize-model.sh`](scripts/customize-model.sh) runs at
`NodeImageBuildTime` and downloads the weights into `/opt/models/qwen`. Things it
gets right that commonly break a bake:

- The node image ships `python3` but not the `venv` module, so it installs
  `python3-venv` first (otherwise `python3 -m venv` fails with
  `ensurepip is not available` and the bake fast-fails in ~2 min).
- Ubuntu 24.04 is PEP-668 managed, so it installs into a venv rather than
  `pip install` into the system Python.
- `huggingface_hub` 1.x dropped the `[cli]` extra and the `huggingface-cli`
  command, so it uses the current `hf download` CLI — with **no trailing
  positional arguments** (those are treated as filenames).
- **Reproducible + lean:** it pins `huggingface_hub` and the model revision
  (`--revision`) so repeat bakes are identical, and deletes the build-only venv +
  apt metadata at the end so they don't bloat the prepared VHD.

> **Prerequisites for the bake:** the build VM needs outbound HTTPS to
> `huggingface.co`. This example uses a public model
> (`Qwen/Qwen2.5-7B-Instruct`) and is intentionally credential-free. Hugging Face
> rate-limiting can fail a bake late (after ~35 min of work), so pin a specific
> model revision for repeatable results.
>
> **Gated/private models — do not inline a token.** The customization script runs
> with `set -x` and is serialized verbatim into the PIS resource, so an inline
> `HF_TOKEN`/`--token` would leak into build logs and the stored spec. If you must
> pull a gated model, fetch the token at bake time from a secret store (e.g. an
> IMDS-authenticated call to Key Vault) with tracing disabled around it
> (`set +x` … `set -x`), and don't persist it to disk or the marker.

## 2. Create the PIS

```bash
# Build the scripts payload (array of script objects)
jq -n --arg s "$(cat scripts/customize-model.sh)" \
  '[{name:"bake-qwen-weights",script:$s,scriptType:"Bash",
     executionPoint:"NodeImageBuildTime",postScriptAction:"None"}]' > model-scripts.json

az aks prepared-image-specification create \
  -g $RG --subscription $SUB --name model-prepared-image-specification --location $LOC --version v1 \
  --container-images docker.io/vllm/vllm-openai:v0.11.0 \
  --customization-scripts @model-scripts.json
```

(The vLLM image is cached too, so this node can also *serve* the baked model.)

Grant the cluster identity Reader on `model-prepared-image-specification` (see
[the grant](README.md#the-pis-read-permission-grant)).

## 3. Attach a GPU pool with an NVMe-sized Ephemeral OS disk

The key flags are `--node-osdisk-type Ephemeral` and a size **larger than the
cache disk** (the cache on this SKU is ~322 GB, so 400 GB forces NVMe placement):

```bash
PIS_VER_ID=$(az aks prepared-image-specification version show -g $RG \
  --subscription $SUB --pis-name model-prepared-image-specification --name v1 --query id -o tsv)

az aks nodepool add -g $RG --cluster-name $CLUSTER --subscription $SUB \
  --name modelpool --mode User \
  --node-count 1 --node-vm-size $GPU_SKU --zones $ZONE \
  --enable-managed-gpu=true \
  --labels nvidia.com/gpu.deploy.operands=false \
  --node-osdisk-type Ephemeral --node-osdisk-size 400 \
  --prepared-image-specification-id "$PIS_VER_ID"
```

The bake takes ~35–40 min (the 15 GB download dominates). In this run: ~38 min.

**Checkpoint — confirm the OS disk landed on NVMe:**

```bash
MCRG="MC_${RG}_${CLUSTER}_${LOC}"
VMSS=$(az vmss list -g $MCRG --subscription $SUB \
  --query "[?contains(name,'modelpool') && !starts_with(name,'pis')].name" -o tsv)
az vmss show -g $MCRG -n "$VMSS" --subscription $SUB \
  --query "virtualMachineProfile.storageProfile.osDisk.diffDiskSettings" -o json
# expected: { "option": "Local", "placement": "NvmeDisk" }
```

## 4. Confirm the weights are present

```bash
az vmss run-command invoke -g $MCRG -n "$VMSS" --subscription $SUB \
  --command-id RunShellScript --instance-id 0 \
  --scripts 'du -sh /opt/models/qwen; ls /opt/models/qwen | head' \
  --query "value[0].message" -o tsv
```

**Checkpoint:** `/opt/models/qwen` is ~15 GB with all four safetensors shards.

## What baking weights does and doesn't do

| | Effect |
|---|---|
| Node `Ready` time | **Unchanged** — PIS doesn't speed up VM boot or cluster join |
| Hugging Face download at pod start | **Eliminated** — the weights are already on the node |
| Reproducibility | **Improved** — a pinned revision travels with the image |
| First model *load* on a new node | **Still slow** — baked files hydrate from storage on first read |
| Repeat load on the same node | Fast — once read, the data is local and cached |

> **Before you commit to this approach, know the trade-off.** Baking weights does
> not make the model *load* faster. Files baked into a prepared image are
> fetched from storage the first time they're read, so the first model load on each
> new node is **slow** — in our runs ~15 minutes for this 15 GB checkpoint (see
> [Measured results](#validation-status)). PIS also does not change node
> `Ready` time. What baking weights buys you is independence from Hugging Face
> (no egress, no rate-limits, a pinned revision), not latency. If your goal is a
> fast first token, downloading the weights at pod start (from Hugging Face in our
> test) is usually faster than baking them — this example shows the honest numbers so you
> can decide. This matches the AKS cold-start analysis:
> [Reducing AKS cold starts with PIS](https://github.com/Azure/AKS/blob/master/website/blog/2026-10-16-reducing-aks-cold-starts-with-prepared-image-specification/index.md).

## 5. Serve the baked model (no model download)

The pool is managed (`--enable-managed-gpu=true`), so the node already advertises
`nvidia.com/gpu` — no device plugin to install. Run vLLM against the baked weights
via a `hostPath` mount:

> **Note:** `hostPath` volumes are blocked by the baseline Pod Security Standard
> and can be flagged by Deployment Safeguards. Run this pod in a namespace that
> allows `hostPath`, or you'll hit a confusing `Forbidden` admission error.

```bash
kubectl apply -f - <<'YAML'
apiVersion: v1
kind: Pod
metadata:
  name: vllm-model
  labels: { app: vllm-model }
spec:
  restartPolicy: Never
  nodeSelector: { agentpool: modelpool }
  containers:
    - name: vllm
      image: docker.io/vllm/vllm-openai:v0.11.0
      imagePullPolicy: IfNotPresent
      args: ["--model","/models/qwen","--served-model-name","qwen",
             "--gpu-memory-utilization","0.9","--max-model-len","4096"]
      ports: [{ containerPort: 8000 }]
      volumeMounts: [{ name: models, mountPath: /models, readOnly: true }]
      resources:
        requests: { cpu: "2", memory: 8Gi }
        limits: { cpu: "8", memory: 32Gi, nvidia.com/gpu: 1 }
  volumes:
    - name: models
      # read-only host mount of the baked weights; nothing writes to it
      hostPath: { path: /opt/models, type: Directory }
YAML

# wait until the container is actually running, otherwise `logs -f` can exit
# with PodInitializing/ContainerCreating before vLLM prints anything:
kubectl wait --for=jsonpath='{.status.phase}'=Running pod/vllm-model --timeout=600s
kubectl logs -f vllm-model | grep -iE "Loading weights took|Model loading took"
```

**Checkpoint:** vLLM loads the weights from the baked copy, with **no Hugging Face
download and no image pull**. The first load on a new node is **slow** — the baked
files are fetched from storage the first time they're read:

```text
Loading weights took ... seconds   # first load on a fresh node: minutes, not seconds
Model loading took ~14 GiB memory
```

> **Expect a slow first load on each new node.** In our runs the 15 GB checkpoint
> took ~15 minutes to load on a freshly provisioned node (637–987 s across
> nodes), against ~15 s on a repeat load once the data is local. The slow part
> is the first read hydrating from storage, not the GPU or the NVMe device. If
> first-load latency matters, compare it against downloading the weights at pod
> start (from Hugging Face in our test) — that was ~25 s (see
> [Measured results](#validation-status)). (Total time to `/health` also includes
> vLLM's `torch.compile` and CUDA-graph capture, unrelated to PIS.)

### Optional: pre-read the weights before vLLM starts

The hydration cost is a one-time first read per node. If you'd rather it surface
as an explicit step than inside the serving container, add an init container that
reads the files before vLLM starts:

```yaml
initContainers:
  - name: pre-read-weights
    image: docker.io/vllm/vllm-openai:v0.11.0   # baked into the image; IfNotPresent = no pull
    imagePullPolicy: IfNotPresent
    command: ["sh","-c","find /models/qwen -type f | xargs -P 8 -I{} cat {} > /dev/null"]
    volumeMounts: [{ name: models, mountPath: /models, readOnly: true }]
```

This does **not** reduce total time-to-serving — the pod can't serve until the
weights have been read the first time either way, and vLLM already loads with
parallel readers (our 899 s first load was itself parallel), so a parallel
pre-read doesn't make that first read faster. We did **not** measure a startup
speedup from it. Use it only if you want the hydration isolated as an observable
init step; if first-load latency is what you care about, download at pod start
instead. Reuse the baked vLLM image with `IfNotPresent` so the pre-read adds no
registry dependency.

## Troubleshoot

| Symptom | Cause | Fix |
|---|---|---|
| Bake fast-fails ~2 min, `ensurepip is not available` | Node image has no `venv` module | `apt-get install -y python3-venv` at the top of the script (the sample does this) |
| Bake fails `externally-managed-environment` | Ubuntu 24.04 PEP-668 | Install into a venv (the sample does this) |
| `hf download` fails `File not found .../original/*` | Trailing positionals parsed as filenames | Use `hf download REPO --local-dir DIR` only |
| First model load takes many minutes | Baked files hydrate from storage on first read (expected) | One-time per node; pre-warm with parallel readers, or download from co-located storage instead |
| `VMCannotFitEphemeralOSDisk` | SKU doesn't advertise `NvmeDisk`, or size < cache | Use an NVMe-capable SKU, or mount `/dev/nvme0n1` in a boot script instead |
| `diffDiskSettings` shows `CacheDisk` | OS disk small enough to fit the cache | Increase `--node-osdisk-size` above the cache size to force NVMe placement (capacity, not speed) |
| On bake failure, where are the logs? | AKS deallocates (not deletes) the build VM | Find the build VMSS with `az vmss list -g <MCRG> --query "[?starts_with(name,'pis')].name" -o tsv`, `az vmss start` it, then `run-command` to read `/var/lib/waagent/.../pis-script-0/0/std{out,err}` |

## Clean up

```bash
kubectl delete pod vllm-model --ignore-not-found
az aks nodepool delete -g $RG --cluster-name $CLUSTER -n modelpool --subscription $SUB
az aks prepared-image-specification delete -g $RG --name model-prepared-image-specification --subscription $SUB --yes
```

## Validation status

Validated end-to-end on `Standard_NC40ads_H100_v5` (H100 NVL 94 GB), AKS
Kubernetes 1.35.6 / 1.36.5, node image `AKSUbuntu-2404gen2containerd`,
kernel `6.8.0-1073-azure`, containerd 2.3.7, with `--enable-managed-gpu=true` +
`--node-osdisk-type Ephemeral --node-osdisk-size 400` + PIS on one pool:

- PIS `model-prepared-image-specification` baked `Qwen/Qwen2.5-7B-Instruct` (~15 GB,
  pinned revision) + cached the vLLM image. Bake + node ready: ~38–45 min.
- Pool `Succeeded` with `managementMode: Managed`; `diffDiskSettings =
  { option: Local, placement: NvmeDisk }` (OS disk on NVMe, no mount script).
- Node advertised `nvidia.com/gpu: 1` with no manual device-plugin install
  (the managed GPU stack). Node `Ready` time was unchanged by PIS.
- **Image pull eliminated:** the baked vLLM image was `already present on machine`
  — container started in ~23 s vs ~130 s for a cold pull on a standard
  node.
- First model load on a fresh node: ~15 minutes — `Loading weights took
  899 s` in a clean re-run (637–987 s observed across nodes), ~224 s per shard (avg).
  The baked files hydrate from storage on first read.
- Repeat / post-hydration load on the same node: ~15 s (15 GB re-read at
  ~1 GB/s once local; ~2 s fully warm). The one-time first read is the whole cost.
- **Comparison — download instead of bake:** on a standard node, vLLM downloaded
  the same 15 GB from Hugging Face in ~25 s (`hf_transfer`) and loaded it in
  ~2 s. So for *first-load latency*, downloading beat baking here; baking's
  value is avoiding the Hugging Face dependency and pinning the revision, not
  speed. Results are consistent with the
  [AKS cold-start analysis](https://github.com/Azure/AKS/blob/master/website/blog/2026-10-16-reducing-aks-cold-starts-with-prepared-image-specification/index.md).

## Next

The examples are independent — try another, or combine them:

- [Example 2: Pre-cache a container image](2-precache-container-image.md)
- [Example 3: Bake a custom GPU driver](3-custom-gpu-driver.md)
- [Back to the codelab overview](README.md)

Don't forget to [clean up](#clean-up) the H100 pool when you're done.
