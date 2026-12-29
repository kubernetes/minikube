---
title: "macOS vmnet troubleshooting"
weight: 21
description: >
  How to troubleshoot the vmnet network on macOS
---

The `vfkit` and `krunkit` drivers, and the `qemu` driver with the
`socket_vmnet` network, connect the VM to a macOS vmnet network. The VM gets
its IP address from the macOS DHCP server, `bootpd`.

## Failed to get DHCP lease

If the VM does not get an IP address from `bootpd`, `minikube start` fails
with:

```
❌  Exiting due to IF_BOOTPD_FIREWALL: failed to find DHCP lease: could not find an IP address for 82:7d:5c:51:7c:e2
```

This issue is rare, and may be more common on managed machines with custom
network extensions or VPNs. The root cause is not understood, and there is no
known workaround that always works. The steps below fixed the issue for some
users.

### Check if the firewall blocks bootpd

Since macOS 15 the firewall is typically not the cause, but it is worth
checking first.

Check if the firewall is enabled:

```shell
/usr/libexec/ApplicationFirewall/socketfilterfw --getglobalstate
```

If the output is `Firewall is disabled`, the firewall is not blocking `bootpd`.

Check if the firewall allows signed applications such as `bootpd`:

```shell
/usr/libexec/ApplicationFirewall/socketfilterfw --getallowsigned
```

```
Automatically allow built-in signed software ENABLED.
Automatically allow downloaded signed software ENABLED.
```

If built-in signed software is allowed, the firewall is not blocking
`bootpd`. This is the default since macOS 15.

Check if `bootpd` is blocked:

```shell
/usr/libexec/ApplicationFirewall/socketfilterfw --getappblocked /usr/libexec/bootpd
```

If the output is `Incoming connection to /usr/libexec/bootpd is permitted.`,
the firewall is not blocking `bootpd`.

### Unblock bootpd

If the firewall blocks `bootpd`, remove it from the firewall list, add it back,
and unblock it:

```shell
sudo /usr/libexec/ApplicationFirewall/socketfilterfw --remove /usr/libexec/bootpd
sudo /usr/libexec/ApplicationFirewall/socketfilterfw --add /usr/libexec/bootpd
sudo /usr/libexec/ApplicationFirewall/socketfilterfw --unblockapp /usr/libexec/bootpd
```

Then stop the cluster and start it again:

```shell
minikube stop
minikube start
```

### Restart the firewall and bootpd

If `bootpd` is not blocked and the VM still does not get an IP address, try
these steps, and start the cluster again after each one:

1. Terminate the firewall process. macOS starts it again:

   ```shell
   sudo pkill socketfilterfw
   ```

2. Terminate the DHCP server. macOS starts it again on the next DHCP request:

   ```shell
   sudo pkill bootpd
   ```

If nothing else works, reboot the machine.
