---
title: "Drivers"
date: 2019-07-31
weight: 4
description: >
  How to create a new VM Driver
---

This document is written for contributors who are familiar with minikube, who would like to add support for a new VM driver.

This document discusses how to modify minikube, so that this driver may be used by `minikube start --driver=<new_driver>`.

## Built-in drivers

Drivers are included in minikube as code dependencies and registered with an initializer.
Platform-specific drivers use Go build tags to include their implementation only on supported systems.

### Integrating a driver

The integration process has two steps.

1. Create a driver shim within `k8s.io/minikube/pkg/minikube/registry/drvs`
   - Add Go build tag for the supported operating systems
   - Define the driver metadata to register in `DriverDef`
2. Add an import in `pkg/minikube/registry/drvs/init.go` so that the driver may be included by the minikube build process.

### The driver shim

The primary duty of the driver shim is to register a VM driver with minikube, and translate minikube VM hardware configuration into a format that the driver understands.

### Registering your driver

The docs on registry are available here: <https://pkg.go.dev/k8s.io/minikube/pkg/minikube/registry>

[DriverDef](https://pkg.go.dev/k8s.io/minikube/pkg/minikube/registry#DriverDef) is the main
struct to define driver metadata. The core fields are:

- Name: unique name of the driver, it will be used as the unique ID in registry and as
`--driver` option in minikube command

- Config: how to translate a minikube config to driver config. The driver config will be persistent
on your `$USER/.minikube` directory. Most likely the driver config is the driver itself.

- Init: instantiate the driver instance.

Any Questions: please ping your friend [@anfernee](https://github.com/anfernee) or the #minikube Slack channel.
