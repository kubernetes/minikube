---
title: "Building images"
linkTitle: "Building images"
weight: 6
---

Use your fork to test GitHub Actions workflows that build and publish container or iso images. Choose a registry and repository you can push to so your test builds do not publish to the upstream registry namespace. The `kicbase` workflow is covered below; toolchain and ISO workflow settings will be documented here as those workflows adopt this setup.

## Configure your fork's registry

In your fork, go to **Settings → Secrets and variables → Actions**. On the **Variables** tab, set these repository variables before running the workflow:

| Variable | Value | Built-in default |
| --- | --- | --- |
| `KICBASE_REGISTRY` | Your registry host, for example `docker.io` or `quay.io` | `quay.io` |
| `KICBASE_REPO` | Your registry namespace (organization or username) | `minikube` |
| `KICBASE_IMAGE` | Optional image name or path. For Docker Hub, set a single name such as `kicbase-test`, since the default contains a slash. | `build/kicbase` |

On the **Secrets** tab, add these repository secrets:

| Secret | Value |
| --- | --- |
| `QUAY_IO_BUILD_USER` | Registry username or robot account name |
| `QUAY_IO_BUILD_PASSWORD` | Registry password or access token with push access to the destination |

Upstream uses these secrets for Quay. In a fork, use credentials for the registry you actually select, even if it is not Quay. Update the registry and credentials together: the workflow sends these credentials to the configured registry and cannot check which registry they belong to before login.

## Test the kicbase workflow

Enable GitHub Actions in your fork if needed. Open a pull request from a branch in your fork to another branch in the same fork so the workflow can push the new image reference back to the PR branch. Then choose one of these ways to start the build.

### Trigger the build with a PR comment

1. Push the workflow changes you want to test to your fork's default branch (`master` if that is your default). GitHub runs the comment-triggered workflow from the default branch, not from the PR branch.
2. Wait until GitHub Actions shows a pull request workflow run for the current PR head.
3. As the fork owner, comment `ok-to-build-image` on a line by itself on the PR. The build uses the registry variables configured in your fork; there are no per-run inputs.

### Run the workflow manually

1. Make sure the workflow is present on your fork's default branch so GitHub offers **Run workflow**.
2. In your fork's **Actions** tab, select **kicbase → Run workflow**, choose the branch containing the workflow changes you want to test, and enter the fork's PR number as `pr_number`. Unlike a comment-triggered run, this lets you test workflow changes without pushing them to the default branch. The image is still built from the PR head.
3. Leave the destination inputs blank to use your repository variables, or override them for this run using the inputs below.

| Run input | Repository variable | Example for Docker Hub |
| --- | --- | --- |
| `registry` | `KICBASE_REGISTRY` | `docker.io` |
| `repo` | `KICBASE_REPO` | Your Docker Hub namespace |
| `image` | `KICBASE_IMAGE` | `kicbase-test` |

Each non-empty run input takes precedence over its repository variable. If neither is set, that field uses the built-in fallback.

### Verify the result

After either run, check that the image was published to your registry and that the PR was updated to reference it. If other users or jobs need to pull the image, make sure they have pull access.

Upstream does not use the manual inputs or repository variables. Maintainers trigger PR builds by posting `ok-to-build-image` on a line by itself. Those builds use the built-in destination, `quay.io/minikube/build/kicbase`, and upstream's registry secrets.
