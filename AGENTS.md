# Agent instructions for minikube

This repository follows the [Agent Skills](https://agentskills.io/) format so
any compatible coding agent can load project workflows on demand.

## Skills

| Skill | Path | Use when |
|-------|------|----------|
| Commit messages | [`.agents/skills/commit-message/`](.agents/skills/commit-message/) | Writing or reviewing git commit messages |

Prefer these skills over inventing project-specific process. Human contributor
docs live under https://minikube.sigs.k8s.io/docs/contrib/.

## Standing expectations

- Match existing code style and surrounding patches; keep diffs focused.
- Do not commit or push unless the user explicitly asks.
- Commit messages must cover the problem then the solution (see commit-message skill).
- Do not put GitHub closing keywords with `#N` in commit messages; use the PR body.
- AI-assisted drafts are welcome; accuracy against the diff is required.
