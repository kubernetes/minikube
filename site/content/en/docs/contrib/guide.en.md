---
title: "Contributor Guide"
linkTitle: "Guide"
date: 2021-11-09
weight: 1
description: >
  How to become a minikube contributor
---

### Code of Conduct

Be excellent to each other. Please refer to our [Kubernetes Community Code of Conduct](https://git.k8s.io/community/code-of-conduct.md).

### License Agreement

We'd love to accept your patches! Before we can take them, [please fill out either the individual or corporate Contributor License Agreement (CLA)](https://git.k8s.io/community/CLA.md)

### Finding issues to work on

- ["good first issue"](https://github.com/kubernetes/minikube/issues?q=is%3Aissue+is%3Aopen+label%3A%22good+first+issue%22) - issues where there is a clear path to resolution
- ["help wanted"](https://github.com/kubernetes/minikube/issues?utf8=%E2%9C%93&q=is%3Aissue+is%3Aopen+label%3A%22help+wanted%22+) - issues where we've identified a need but not resources to work on them
- ["priority/important-soon"](https://github.com/kubernetes/minikube/issues?q=is%3Aopen+is%3Aissue+label%3Apriority%2Fimportant-soon) or ["priority/important-longterm"](https://github.com/kubernetes/minikube/issues?q=is%3Aopen+is%3Aissue+label%3Apriority%2Fimportant-longterm) - high impact issues that need to be addressed in the next couple of releases.

- Ask on the #minikube Slack if you aren't sure

Once you've discovered an issue to work on:

- Add a comment mentioning that you plan to work on the issue
- Send a PR out that mentions the issue
- Comment on the issue with `/assign` to assign it to yourself

### Set up your development environment

Install the required packages for your platform:

#### Linux

Ubuntu, Debian:

```shell
sudo apt-get update
sudo apt-get install -y build-essential git make golang-go
```

RHEL, CentOS, Fedora:

```shell
sudo dnf install -y gcc git make golang
```

#### macOS

```shell
xcode-select --install
brew install go
```

#### Windows

Install Go, Git for Windows (which includes Git Bash), GNU Make, and Docker Desktop:

```powershell
winget install --id GoLang.Go --exact
winget install --id Git.Git --exact
winget install --id GnuWin32.Make --exact
winget install --id Docker.DockerDesktop --exact
```

Add `C:\Program Files (x86)\GnuWin32\bin` to `PATH`, then run build and test commands from Git Bash.

### clone `minikube`

After forking minikube you can `clone` for best practices use the following instruction:

```bash
git clone git@github.com:kubernetes/minikube.git
cd minikube
git remote rename origin upstream
git remote set-url --push upstream NO_PUSH
git remote add origin git@github.com:<YOUR_GITHUB_USERNAME>/minikube.git
```

### Contributing A Patch

1. Submit an issue describing your proposed change
2. A reviewer will respond to your issue promptly.
3. If your proposed change is accepted, and you haven't already done so, sign the [Contributor License Agreement (CLA)](https://git.k8s.io/community/CLA.md)
4. Fork the minikube repository, develop and test your code changes.
   - Before test, you may need to install some [prerequisites]({{< relref "/docs/contrib/testing.en.md#prerequisites" >}}).
5. Submit a pull request.

### Writing commit messages

Write a commit message that gives someone reading the commit later enough context to answer these questions:

- **Why the change is needed:** Describe the problem or motivation. When relevant, explain who or what is affected and under what conditions.
- **What changed:** Describe the intended behavior or key implementation change so readers can understand it without reconstructing it from the diff. Back up any claims about performance or resource use with measurements.
- **Why this is the right change:** Explain how the approach addresses the problem and note important trade-offs.
- **Where to find more info:** Link to relevant issues or pull requests when they add context. The message itself should explain the problem and the reasoning behind the change.

Use `scope: Short description of the change` for the subject line. Choose a scope that names the component or area affected so the change can be categorized in the release notes.

For formatting and style, follow the [Kubernetes commit message guidelines](https://www.kubernetes.dev/docs/guide/pull-requests/#commit-message-guidelines).

## Contributing larger changes

To get feedback on a larger, more ambitious changes, create a PR containing your idea using the [MEP (minikube enhancement proposal) template](https://github.com/kubernetes/minikube/tree/master/enhancements). This way other contributors can comment on design issues early on, though you are welcome to work on the code in parallel.

If you send out a large change without a MEP, prepare to be asked by other contributors for one to be included within the PR.

### Commit messages

Follow the Kubernetes
[Commit Message Guidelines](https://www.kubernetes.dev/docs/guide/pull-requests/#commit-message-guidelines):
imperative subject, body that explains the **problem** then the **solution**,
wrap at 72 columns. Title-only commits are not enough unless the problem and
solution fit in one line.

Do **not** use GitHub closing keywords (`fixes`, `closes`, …) with `#N` in the
**commit message** — that applies `do-not-merge/invalid-commit-message`. Put
`Fixes #N` in the **pull request description** instead. Avoid `@mentions` in
commits.

If you use a coding agent (Cursor, Claude Code, Copilot, Codex, and others that
support [Agent Skills](https://agentskills.io/)), point it at:

[`.agents/skills/commit-message/`](https://github.com/kubernetes/minikube/tree/master/.agents/skills/commit-message)

Ask the agent to draft or revise the commit message from your diff. AI drafts
are fine when they accurately describe the change.

### Style Guides

For coding, refer to the [Kubernetes Coding Conventions](https://github.com/kubernetes/community/blob/master/contributors/guide/coding-conventions.md#code-conventions)

For documentation, refer to the [Kubernetes Documentation Style Guide](https://kubernetes.io/docs/contribute/style/style-guide/)
