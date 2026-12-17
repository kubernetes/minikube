#!/bin/bash

# Copyright 2026 The Kubernetes Authors All rights reserved.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# This script runs in the prow pod. minikube and the tests run here and use the
# ssh driver to provision the boskos VM prepared by ssh_host_setup.sh.
# SSH_IP, SSH_USER and SSH_KEY are set by the minitest ssh tester.

set -e
set -x

OS="linux"
ARCH="amd64"
DRIVER="ssh"
CONTAINER_RUNTIME="containerd"
EXTRA_TEST_ARGS=""
JOB_NAME="SSH_Containerd_Linux_x86"
#  marking all directories ('*') as trusted, since .git belongs to root, not minikube  user
git config --global --add safe.directory '*'
COMMIT=$(git rev-parse HEAD)
MINIKUBE_LOCATION=$COMMIT

: "${SSH_IP:?SSH_IP is not set}"
: "${SSH_USER:?SSH_USER is not set}"
: "${SSH_KEY:?SSH_KEY is not set}"

# fail early if the VM is not reachable
ssh -i "$SSH_KEY" -o StrictHostKeyChecking=no -o BatchMode=yes "${SSH_USER}@${SSH_IP}" sudo -n true

EXTRA_START_ARGS="--ssh-ip-address=${SSH_IP} --ssh-user=${SSH_USER} --ssh-key=${SSH_KEY}"

source ./hack/prow/common.sh