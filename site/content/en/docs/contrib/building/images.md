---
title: "Building images"
linkTitle: "Building images"
weight: 6
---

Learn how to configure your fork and use GitHub Actions to build kicbase, the Buildroot toolchain, and the minikube ISO for a pull request.

## Configure your fork

Enable GitHub Actions in your fork if needed. Both build methods use a pull request between two branches in your fork so the workflow can commit the new image reference back to the PR branch.

Your fork does not inherit upstream registry credentials, so pushes to the default repositories will fail. In your fork, go to **Settings → Secrets and variables → Actions**. On the **Variables** tab, set the repository variable for each workflow you want to test to a registry path you can push to:

| Workflow | Repository variable | Built-in default |
| --- | --- | --- |
| Build Kicbase | `KICBASE_REPOSITORY` | `quay.io/minikube/build/kicbase` |
| Build Toolchain | `TOOLCHAIN_REPOSITORY` | `quay.io/minikube/build/toolchain` |
| Build ISO | `ISO_REPOSITORY` | `quay.io/minikube/build/iso` |

Use a repository path without a scheme, tag, or digest. This also applies to the manual `repository` override. If you publish a toolchain in your fork, make its repository publicly readable: Test Toolchain and Build ISO pull the pinned toolchain without registry credentials.

On the **Secrets** tab, add these repository secrets:

| Secret | Value |
| --- | --- |
| `QUAY_IO_BUILD_USER` | Registry username or robot account name |
| `QUAY_IO_BUILD_PASSWORD` | Registry password or access token with push access to the destination |

Upstream uses these secrets for Quay. In a fork, use credentials for the registry you actually select, even if it is not Quay. Update the registry and credentials together: the workflow sends these credentials to the configured registry and cannot check which registry they belong to before login.

## Start a build

Use **Run workflow** (`workflow_dispatch`) for routine image builds. It builds from the PR head without changing your fork's default branch. Use a PR comment only when you need to test changes to the workflow's comment handling.

### Build manually (recommended)

1. Commit your changes on a feature branch and push it to your fork. For example:

   ```shell
   git push -u origin my-feature-branch
   ```

2. Open a PR from `my-feature-branch` to `master` in your fork.
3. In your fork's **Actions** tab, select the workflow and choose **Run workflow**. The workflow must already exist on the default branch for the button to appear.
4. Select the PR branch and enter the PR number. Use the optional `repository` input if you need to override the configured destination.

### Build with a PR comment

Use this option to test changes to how a workflow handles build comments. GitHub reads the comment-triggered workflow from your fork's default branch, but builds the image from the PR head.

1. From your feature branch, push it to your fork, then force-push it to your fork's `master` so GitHub uses the updated workflow. Make sure `origin` points to your fork, not upstream.

   ```shell
   git push -u origin my-feature-branch
   git push -f origin my-feature-branch:master
   ```

2. Create a test branch with a dummy change so the PR has a diff against `master`:

   ```shell
   git checkout -b test-my-feature-branch
   echo 'Test image build' > test-build.txt
   git add test-build.txt
   git commit -m "Trigger a test image build"
   git push -u origin test-my-feature-branch
   ```

3. Open a PR in your fork from `test-my-feature-branch` to your fork's `master`.
4. Wait for GitHub Actions to show a PR workflow run for the current PR head. Then, as the fork owner, post `/build-{subject}` on a line by itself in a PR comment. This runs `build-{subject}.yml`. See the image sections below for the exact commands.

## Image details

All three build workflows tag PR builds as `<base-version>-<unix-timestamp>-<pr-number>` and record that tag in the OCI index annotation `org.opencontainers.image.version`.

### kicbase

<!-- TODO: Link build-kicbase.yml and pkg/minikube/build/kicbase.json to their GitHub sources on upstream master after merge. -->

Minikube uses kicbase to run Kubernetes nodes with the Docker and Podman drivers. Rebuild it when you change the base image or the software installed in it.

| Detail | kicbase |
| --- | --- |
| Format | Container image |
| Base version | Semantic version with a `v` prefix, e.g. `v1.39.0` |
| Version file | `VERSION` at the repository root |
| Build workflow | Build Kicbase (`.github/workflows/build-kicbase.yml`) |
| Build comment | `/build-kicbase` |
| PR status | `Build / Kicbase` |

After publishing the image, the workflow updates `pkg/minikube/build/kicbase.json` in the PR.

### Buildroot toolchain

<!-- TODO: Link build-toolchain.yml and deploy/toolchain/toolchain.json to their GitHub sources on upstream master after merge. -->

The toolchain packages the prebuilt Buildroot compiler and related tools used to build the minikube ISO. Rebuild it when you change the Buildroot version, toolchain settings, or patches for Buildroot or Linux headers.

| Detail | Buildroot toolchain |
| --- | --- |
| Format | Gzip-compressed tarball (`.tar.gz`) per architecture, published as an OCI artifact |
| OCI artifact type | `application/vnd.io.k8s.minikube.toolchain.v1` |
| Base version | Buildroot version (`yyyy.mm.N`), e.g. `2025.02.16` |
| Version file | `deploy/toolchain/VERSION` |
| Build workflow | Build Toolchain (`.github/workflows/build-toolchain.yml`) |
| Build comment | `/build-toolchain` |
| PR status | `Build / Toolchain` |

After publishing the toolchain, the workflow updates `deploy/toolchain/toolchain.json` in the PR with the OCI index digest and the toolchain input hash for each architecture.

### minikube ISO

<!-- TODO: Link build-iso.yml and pkg/minikube/build/iso.json to their GitHub sources on upstream master after merge. -->

Minikube uses the ISO to boot Kubernetes nodes with VM drivers. Build ISO builds for `amd64` and `arm64` using the pinned Buildroot toolchain rather than compiling a new one. For local builds, see [Building the minikube ISO](../iso).

| Detail | minikube ISO |
| --- | --- |
| Format | ISO file (`.iso`) per architecture, published as an OCI artifact |
| OCI artifact type | `application/vnd.io.k8s.minikube.iso.v1` |
| Base version | Semantic version with a `v` prefix, e.g. `v1.39.0` |
| Version file | `VERSION` at the repository root |
| Build workflow | Build ISO (`.github/workflows/build-iso.yml`) |
| Build comment | `/build-iso` |
| PR status | `Build / ISO` |

Before building, the workflow checks that the pinned toolchain matches the PR's toolchain inputs for each architecture. If those inputs haven't changed, run Build ISO directly. If they have changed, run Build Toolchain for the same PR first. Wait for it to update the pin and for the Test Toolchain checks to pass on the updated PR head, then run Build ISO.

After publishing the ISO files, the workflow updates `pkg/minikube/build/iso.json` in the PR.

## Testing the toolchain

<!-- TODO: Link test-toolchain.yml to its GitHub source on upstream master after merge. -->

Test Toolchain (`.github/workflows/test-toolchain.yml`) checks that the pinned toolchain and its dependencies can build a sample package. It reports `Test Toolchain / amd64` and `Test Toolchain / arm64` on PRs that change the toolchain, ISO build files, or test workflow, and can also be run manually.
