---
title: "Ubuntu 26.04 Minimal on AKS: What Changed and What to Test"
date: "2026-12-09"
description: "Ubuntu 26.04 is GA on AKS. Learn what changed in the minimal node image, the gotchas to watch for, and how to test and roll back with versioned OS SKUs."
authors: ["ally-ford", "cameron-meissner"]
tags:
  - operations
  - best-practices
  - security
  - networking
keywords: ["AKS", "Ubuntu 26.04", "Ubuntu minimal", "node image", "OS SKU", "Ubuntu2604", "iptables-nft"]
draft: true
---

Ubuntu 26.04 is now generally available (GA) on Azure Kubernetes Service (AKS), and it becomes the default Ubuntu version for node pools starting with Kubernetes 1.38. Ubuntu 26.04 ships as a minimal node image, which means fewer packages on every node, a newer kernel, and a few behavior changes that can catch workloads off guard. This post covers what's different from the Ubuntu 24.04 node image, the gotchas to watch for, and how to use versioned OS SKUs to test the move and roll back if something breaks.

<!-- truncate -->

## Announcing Ubuntu 26.04 GA on AKS

Ubuntu 26.04 LTS is generally available as a node OS on AKS. Here's what that means for your node pools:

- **Default OS SKU (`Ubuntu`)**: Starting with Kubernetes 1.38, node pools that use the `Ubuntu` OS SKU move to Ubuntu 26.04 automatically when you upgrade the Kubernetes version.
- **Versioned OS SKU (`Ubuntu2604`)**: Starting with Kubernetes 1.36, use `--os-sku Ubuntu2604` to move to Ubuntu 26.04 on your own schedule, without waiting for a Kubernetes upgrade.
- **Staying on Ubuntu 24.04**: To keep Ubuntu 24.04 on Kubernetes 1.38, specify the `Ubuntu2404` OS SKU. Kubernetes 1.38 is the last version that supports Ubuntu 24.04, so you need to move to Ubuntu 26.04 before you upgrade past 1.38.

For step-by-step instructions, see [Migrate to a new OS version](https://learn.microsoft.com/azure/aks/upgrade-os-version#migrate-to-a-new-os-version) in the AKS documentation. The rest of this post covers what to test before you migrate.

## Why a minimal image

Every package on a node is something to patch, scan, and reason about. The Ubuntu 26.04 node image starts from Ubuntu's minimal cloud image and adds only what AKS needs to run Kubernetes. Compared with the Ubuntu 24.04 node image, the 26.04 minimal image installs roughly 30% fewer packages (about 530 versus 750 in recent `202612` releases). Fewer packages means a smaller attack surface and fewer CVEs to track over the life of the node.

Canonical designs [Minimal Ubuntu](https://ubuntu.com/blog/minimal-ubuntu-released) for fully automated operations at scale. It keeps the components needed to boot and manage the system, and it removes features meant for interactive use, such as editors, documentation, and locales. It's still fully compatible with the Ubuntu archive, so any Ubuntu package works on a minimal image. That model fits Kubernetes nodes well: AKS builds, patches, and replaces the node image for you, and you rarely need to sign in to a node.

The trade-off is that tools you may have relied on when you SSH into a node or run scripts on the host are no longer there by default. If your workloads only run in containers and never touch the host, you'll likely notice little difference. If you run privileged DaemonSets, host-level agents, or node debugging scripts, read on.

## What changed in the Ubuntu 26.04 minimal image

### OS and kernel

| Component | Ubuntu 24.04 node image | Ubuntu 26.04 minimal node image |
|---|---|---|
| Kernel | 6.8 (`linux-azure`) | 7.0 (`linux-azure`) |
| systemd | 255 | 259 |
| Python on the host | 3.12 | 3.14 |
| `sudo` | `sudo` | `sudo-rs` (Rust implementation) |
| Core utilities | GNU coreutils | `rust-coreutils` (uutils) by default |
| Host `/tmp` | On the OS disk | `tmpfs` (memory-backed) |
| VM generation | Gen1 and Gen2 | Gen2 only |

The containerd and kubelet versions are the same across both images for a given Kubernetes version, so the Kubernetes layer doesn't change. The changes are in the host OS underneath it. Several of these, including `sudo-rs`, `rust-coreutils`, the `tmpfs` mount for `/tmp`, and the removal of cgroup v1 support in systemd, are Ubuntu 26.04 platform changes from Canonical rather than AKS-specific choices. For the full list, see the [Ubuntu 26.04 LTS summary for LTS users](https://documentation.ubuntu.com/release-notes/26.04/summary-for-lts-users/).

### Packages that aren't preinstalled anymore

Common host utilities that ship on the 24.04 node image but not on the 26.04 minimal image include:

- **Editors and pagers**: `vim`, `nano`, `less`, `man-db`
- **Network debugging**: `tcpdump`, `iputils-ping`, `mtr-tiny`
- **Process and system debugging**: `strace`, `lsof`, `numactl`, `sosreport`, `trace-cmd`
- **Storage tooling**: `lvm2`, `mdadm`, `multipath-tools`, `open-iscsi`, `cryptsetup`, `btrfs-progs`
- **General utilities**: `git`, `rsync`, `tmux`, `bc`, `gawk`, `cpio`
- **Python libraries**: host-level `python3-*` packages such as `boto3`, `dateutil`, and `six`

AKS still installs the packages it needs to bootstrap and operate the node, including `iptables`, `nftables`, `conntrack`, `ethtool`, `jq`, `cron`, `rsyslog`, `nfs-common`, `cifs-utils`, `libc6-dev` for GPU driver installation, and `lshw` for GPU monitoring.

For the full package list in any release, see the [AgentBaker release notes for Ubuntu 26.04](https://github.com/Azure/AgentBaker/tree/master/vhdbuilder/release-notes/AKSUbuntu/gen2/2604minimalcontainerd).

### Kernel and runtime defaults worth knowing about

The move from Linux 6.8 to 7.0 brings changes that don't show up in a quick `sysctl` diff. In our side-by-side comparison of a 24.04 node and a 26.04 node with the same VM size and Kubernetes version, these stood out:

| Area | Ubuntu 24.04 | Ubuntu 26.04 | What to watch for |
|---|---|---|---|
| Kernel preemption model | Voluntary | Lazy | Latency and throughput under CPU contention, especially for latency-sensitive services |
| Block device read-ahead (OS and temp disk) | 128 KiB | 4 MiB | Page cache use and memory pressure for I/O-heavy workloads |
| TCP receive buffer max (`net.ipv4.tcp_rmem`) | 6 MiB | 32 MiB | Socket memory under many concurrent connections |
| Socket send buffer max (`net.core.wmem_max`) | 208 KiB | 4 MiB | Same as above |
| Max open files ceiling (`fs.nr_open`) | 1,048,576 | 2,147,483,584 | Agents or apps that assume the old limit |
| AppArmor `restrict_unprivileged_unconfined` | 0 | 1 | Sandboxing tools that rely on profile transitions |
| cgroup v1 support | Available | Removed from systemd and the kernel's v1 memory and cpuset controllers | Legacy tools that still expect cgroup v1 mounts |
| DCCP protocol | Available | Removed | Rare, but any app using DCCP won't work |

Several things stayed the same. AKS nodes still run cgroup v2, transparent huge pages still default to `madvise`, the shared `vm.*` sysctls were identical, and the TCP congestion control (`cubic`) and queueing discipline (`fq_codel`) didn't change. These numbers come from a configuration comparison, not a performance benchmark, so treat them as a list of things to test rather than as regressions.

## Gotchas to watch for

### iptables-legacy no longer works in containers

:::caution
This is the gotcha most likely to break workloads during migration.
:::

Newer kernels, including the 7.0 kernel in Ubuntu 26.04, don't enable the legacy iptables back end by default. The host uses `iptables-nft`, but any container that calls `iptables-legacy` fails.

The tricky part is that many container images still symlink `iptables` to `iptables-legacy`, even when `iptables-nft` is installed in the same image. A container that worked on Ubuntu 24.04 crashes on 26.04 with an error like this:

```output
iptables (legacy): can't initialize iptables table `nat': Table does not exist
```

Affected pods typically go into `CrashLoopBackOff`. The fix is to use the nftables back end, for example by pointing the `iptables`, `iptables-save`, and `iptables-restore` symlinks in the image at their `-nft` variants.

Check every privileged container that programs iptables rules on the node, including CNI plugins, service meshes, network policy engines, security agents, and custom init containers. To see which back end an image uses, run:

```bash
kubectl run ipt-check --rm -it --restart=Never --image=<your-image> -- iptables --version
```

If the output shows `(legacy)`, update the image to use `iptables-nft` before you move those workloads to Ubuntu 26.04.

### Host /tmp now uses memory

Starting with Ubuntu 26.04, Canonical ships the upstream systemd `tmp.mount` unit, so the host `/tmp` is a `tmpfs` file system backed by RAM. It's sized to half of the node's memory by default. On Ubuntu 24.04, `/tmp` lives on the OS disk.

This matters if anything writes large files to the host `/tmp`, such as a `hostPath` volume that points at `/tmp`, a privileged agent that stages downloads or crash dumps there, or a node script. On Ubuntu 26.04, those files count against node memory instead of disk space. Under memory pressure, they can contribute to evictions. Move large scratch data to a path on disk, like the temporary disk at `/mnt`, or use an `emptyDir` volume so the kubelet tracks and limits it.

### Host debugging tools are missing

If your runbooks SSH into nodes and run `tcpdump`, `strace`, or `vim`, they'll fail on Ubuntu 26.04. Canonical provides an `unminimize` tool that restores the standard Ubuntu Server package set.

:::caution
Don't run `unminimize` or install packages directly on AKS nodes. Those changes drift from the tested node image and are lost on the next reimage or node image upgrade.
:::

Use an ephemeral debug container instead. It brings its own tools and leaves the node unchanged:

```bash
kubectl debug node/<node-name> -it --image=mcr.microsoft.com/azurelinux/base/core:3.0
```

Inside the debug pod, the node's root file system is mounted at `/host`. Install the tools you need in the debug container with `tdnf install`, or use an image that already includes them.

### Host scripts and agents that depend on removed packages

Privileged DaemonSets and node scripts sometimes call host binaries directly through `nsenter` or `chroot /host`. Look for scripts that:

- Call host Python and import libraries such as `boto3`, `six`, or `dateutil`, or that assume Python 3.12.
- Use storage tools such as `iscsiadm`, `multipath`, `lvm`, or `mdadm` from the host. Confirm with your CSI driver vendor that the driver ships these tools in its own container.
- Parse output from `sudo` or core utilities such as `ls`, `date`, or `stat`. Canonical notes that `rust-coreutils` isn't fully compatible with GNU coreutils yet, and `cp`, `mv`, and `rm` still come from GNU because of unresolved bugs. The GNU versions remain installed with a `gnu` prefix, such as `gnuls` and `gnudate`, so a script that depends on GNU behavior can call those directly. `sudo-rs` also differs from the original `sudo` in some flags and configuration options.

### Gen2 VM sizes only and no FIPS

Ubuntu 26.04 node pools require a VM size that supports Generation 2 VMs. FIPS isn't supported on Ubuntu 26.04 or Ubuntu 24.04 yet, so this migration doesn't apply to FIPS-enabled node pools. For current FIPS OS options, see [Enable FIPS for AKS node pools](https://learn.microsoft.com/azure/aks/enable-fips-nodes).

## Use versioned OS SKUs to test and roll back

AKS gives you two ways to pick an Ubuntu version:

- **`Ubuntu`** is the default OS SKU. The Ubuntu version follows your Kubernetes version, so a Kubernetes upgrade can move you to a new Ubuntu version automatically.
- **Versioned OS SKUs** like **`Ubuntu2404`** and **`Ubuntu2604`** pin a specific Ubuntu version, independent of your Kubernetes version.

Versioned SKUs let you change the OS on your own schedule, and changing back is a single command. Here's a migration flow that keeps rollback simple.

```mermaid
flowchart LR
    A["Ubuntu 24.04<br/>node pools"] -->|Add test node pool| B["Ubuntu2604<br/>test workloads"]
    B -->|Validated| C["Update node pools<br/>to Ubuntu2604"]
    C -->|Issues found| D["Roll back<br/>to Ubuntu2404"]
    D -->|Fix and retry| C
```

### Step 1: Add a test node pool on Ubuntu 26.04

Create a small test node pool with the `Ubuntu2604` OS SKU on a cluster running Kubernetes 1.36 or later:

```bash
az aks nodepool add \
    --resource-group $RESOURCE_GROUP \
    --cluster-name $CLUSTER_NAME \
    --name ub2604 \
    --os-sku Ubuntu2604 \
    --node-vm-size Standard_D4s_v5 \
    --node-count 2
```

Confirm the nodes are running Ubuntu 26.04:

```bash
kubectl get nodes -l agentpool=ub2604 -o wide
```

The `OS-IMAGE` column should show `Ubuntu 26.04`, and `KERNEL-VERSION` should show a `7.0` kernel.

### Step 2: Validate your workloads

Run the workloads you want to test on the test nodes, then use the gotchas in this post as your test plan:

1. Check that every DaemonSet pod on the test node pool is `Running` and not restarting. Look closely at networking, security, and monitoring agents.
1. Run your node debugging runbooks with `kubectl debug` instead of SSH.
1. For latency-sensitive or I/O-heavy workloads, compare p50 and p99 latency, throughput, and memory use against the same workload on Ubuntu 24.04 nodes.
1. Watch for `OOMKilled` pods or eviction events that could point to changes in page cache or socket buffer use.

### Step 3: Migrate existing node pools in place

When the test node pool looks good, move existing node pools by updating the OS SKU. AKS reimages the nodes with the Ubuntu 26.04 node image and honors your node pool's surge settings and [PodDisruptionBudgets](https://kubernetes.io/docs/concepts/workloads/pods/disruptions/).

```bash
az aks nodepool update \
    --resource-group $RESOURCE_GROUP \
    --cluster-name $CLUSTER_NAME \
    --name $NODE_POOL_NAME \
    --os-sku Ubuntu2604
```

Start with lower-risk node pools and work toward production.

### Step 4: Roll back if you find an issue

If something breaks after the migration, update the OS SKU back to `Ubuntu2404`. AKS reimages the nodes with the latest Ubuntu 24.04 node image:

```bash
az aks nodepool update \
    --resource-group $RESOURCE_GROUP \
    --cluster-name $CLUSTER_NAME \
    --name $NODE_POOL_NAME \
    --os-sku Ubuntu2404
```

Rolling back buys you time to fix the underlying problem, such as updating a container image to use `iptables-nft`. It isn't a permanent home, though. `Ubuntu2404` is supported through Kubernetes 1.38, so plan to finish the move to Ubuntu 26.04 before you upgrade past that version.

### Optional: Return to the default SKU

Once you upgrade to Kubernetes 1.38 or later, where Ubuntu 26.04 is the default, you can switch from `Ubuntu2604` back to `Ubuntu` with the same `az aks nodepool update` command. You'll then pick up future Ubuntu versions automatically through Kubernetes upgrades. If you'd rather control every OS change yourself, stay on versioned SKUs and repeat this flow for each new release.

## Clean up

Delete the test node pool when you're done testing:

```bash
az aks nodepool delete \
    --resource-group $RESOURCE_GROUP \
    --cluster-name $CLUSTER_NAME \
    --name ub2604
```

## Next steps

- Read [Upgrade the OS version for your AKS nodes](https://learn.microsoft.com/azure/aks/upgrade-os-version) for supported OS SKUs and Kubernetes version ranges.
- Review [Recommendations for major OS version upgrades with AKS](https://blog.aks.azure.com/2025/10/7/os-version-upgrades) for broader guidance on testing and rollback.
- Read Canonical's [Ubuntu 26.04 LTS release notes](https://documentation.ubuntu.com/release-notes/26.04/summary-for-lts-users/) for every platform change since Ubuntu 24.04.
- Learn how to [connect to AKS nodes with kubectl debug](https://learn.microsoft.com/azure/aks/node-access).
- Follow the [AKS release notes](https://github.com/Azure/AKS/releases) for node image updates.

If you run into a migration issue that isn't covered here, open an issue in the [AKS GitHub repository](https://github.com/Azure/AKS/issues) so we can add it to our guidance.
