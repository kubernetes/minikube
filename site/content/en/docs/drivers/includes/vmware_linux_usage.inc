## Requirements

* VMware Workstation
* The `vmrun` and `vmware-vdiskmanager` commands must be available in your `PATH`

## Driver Installation

First install [VMware Workstation](https://www.vmware.com/products/desktop-hypervisor/workstation-and-fusion) for Linux.

The installer normally places `vmrun` and `vmware-vdiskmanager` in `/usr/bin`. Verify that they can be found:

```shell
which vmrun vmware-vdiskmanager
```

## Usage

Start a cluster using the vmware driver:

```shell
minikube start --driver=vmware
```

To make vmware the default driver:

```shell
minikube config set driver vmware
```

## Networking

minikube first asks `vmrun` for the IP address of the VM, and falls back to reading the VMware DHCP configuration and lease files (`/etc/vmware/vmnet*/dhcpd/dhcpd.conf` and `/etc/vmware/vmnet*/dhcpd/dhcpd.leases`). If minikube cannot determine the IP address of the VM, make sure that the VMware network services are running.
