---
title: "Drivers"
linkTitle: "Drivers"
weight: 8
no_list: true
description: >
  Configuring various minikube drivers
aliases:
  - /docs/reference/drivers
---
minikube can be deployed as a VM, a container, or bare-metal.

Here is what's supported:

## Linux

* [Docker]({{<relref "docker.md">}}) - container-based (preferred)
* [KVM2]({{<relref "kvm2.md">}}) - VM-based (preferred)
* [VirtualBox]({{<relref "virtualbox.md">}}) - VM
* [QEMU]({{<relref "qemu.md">}}) - VM
* [None]({{<relref "none.md">}}) -  bare-metal
* [Podman]({{<relref "podman.md">}}) - container-based (experimental)
* [SSH]({{<relref "ssh.md">}}) - remote ssh


## macOS

* [Docker]({{<relref "docker.md">}}) - VM + Container (preferred)
* [VirtualBox]({{<relref "virtualbox.md">}}) - VM
* [Parallels]({{<relref "parallels.md">}}) - VM
* [VMware Fusion]({{<relref "vmware.md">}}) - VM
* [QEMU]({{<relref "qemu.md">}}) - VM
* [Podman]({{<relref "podman.md">}}) - VM + Container (experimental)
* [VFkit]({{<relref "vfkit.md">}}) - VM (preferred)
* [Krunkit]({{<relref "krunkit.md">}}) - VM (experimental)
* [SSH]({{<relref "ssh.md">}}) - remote ssh

## Windows

* [Hyper-V]({{<relref "hyperv.md">}}) - VM (preferred)
* [Docker]({{<relref "docker.md">}}) - VM + Container (preferred)
* [VirtualBox]({{<relref "virtualbox.md">}}) - VM
* [VMware Workstation]({{<relref "vmware.md">}}) - VM
* [QEMU]({{<relref "qemu.md">}}) - VM (experimental)
* [Podman]({{<relref "podman.md">}}) - VM + Container (experimental)
* [SSH]({{<relref "ssh.md">}}) - remote ssh
