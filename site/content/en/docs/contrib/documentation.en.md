---
linkTitle: "Documentation"
title: "Contributing to minikube documentation"
date: 2019-07-31
weight: 2
aliases:
  - /docs/contribution-guidelines/
---

minikube's documentation is in [Markdown](https://www.markdownguide.org/cheat-sheet/), and generated using the following tools:

* [Hugo](https://gohugo.io)
* [Docsy](https://www.docsy.dev)

In production, the minikube website is served using [Netlify](https://netlify.com/)

## Small or cosmetic contributions

Use GitHub's repositories and markdown editor as described by [Kubernetes's general guideline for documentation contributing](https://kubernetes.io/docs/contribute/start/#submit-a-pull-request)

## Local documentation website

To serve documentation pages locally, clone the `minikube` repository and run:

```shell
make site
```

Notes :

* On GNU/Linux, golang package shipped with the distribution may not be recent enough. Use the latest version.
* On Windows, our site currently causes Hugo to `panic`.

## Lint

We recommend installing [markdownlint](https://github.com/markdownlint/markdownlint) to find issues with your markdown file. Once installed, you can use this handy target:

```shell
make mdlint
```

## Style Guidelines

We follow the [Kubernetes Documentation Style Guide](https://kubernetes.io/docs/contribute/style/style-guide/)

## Linking between documents

For compile-time checking of links, use one of the following forms to link between documentation pages:

```go-html-template
{{</* relref "document.md" */>}}
{{</* relref "#anchor" */>}}
{{</* relref "document.md#anchor" */>}}
{{</* relref "/blog/my-post" */>}}
{{</* relref "/blog/my-post.md" */>}}
```

Use `relref` rather than `ref` for links within this site. `ref` renders an absolute URL using the production hostname, so links in a Netlify deploy preview would send reviewers to the live site, where new pages may not exist yet. For the same reason, don't hardcode `https://minikube.sigs.k8s.io/...` URLs to link between pages.

For more information, please see [Hugo: Links and Cross References](https://gohugo.io/content-management/cross-references/)

## Pull Request Previews

When reviewing documentation PRs, look for the deployment
preview check in the pull request's checks section.

Click the `Details` link to open the documentation preview,
or copy the link address to share the preview.

![Screenshot showing the deployment preview check and Details link](https://github.com/user-attachments/assets/2cb4b5c4-8dfa-4ba8-8e6e-db1e6f7c05bd)
