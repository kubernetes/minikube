---
title: "Roadmap"
date: 2019-07-31
weight: 4
description: >
  Development Roadmap
---

This roadmap is a living document outlining the major technical improvements which we would like to see in minikube over the next year, divided by how they apply to our [guiding principles]({{< relref "/docs/contrib/principles" >}})

Please send a PR to suggest any improvements to it.

# 2025

## (#1) AI

- [x] Add new macOS driver "krunkit" for GPU

## (#2) Documentation

- [ ] Update outdated upstream documentation

## (#3) Docker

- [ ] Change the default container runtime from "docker" to "containerd"

## (#4) Podman

- [ ] Make Podman driver less experimental, more stable like Docker driver

## (#5) libmachine Refactor

- [x] Move minikube-machine inside minikube, remove Docker Machine everywhere
