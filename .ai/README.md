# AI folder

One place for all guidance read by AI assistants (Claude Code, Cursor, Gemini, Copilot) and new developers.
The source of truth is here; `CLAUDE.md` and `AGENTS.md` at the root only point to this folder.

| Folder | Contents | When to read |
|---|---|---|
| `rules/` | Mandatory rules and prohibitions. Must not be violated. | Always, before changing anything |
| `skills/` | Recipes for one type of task (how to create a module, write tests, etc.) | When the task matches |
| `plans/` | Roadmap and the plan for the current phase | When choosing what to work on next |

Guides for people (operators, admins, API users, developers) live in `docs/guides/`, not here. Each guide has an English source and an Indonesian `.id.md` translation:

| Guide | Audience | Read it when |
|---|---|---|
| [Developer Handbook](../docs/guides/developer.md) | Maintainers of this code | Starting on the codebase; best first read for a new maintainer |
| [Operator Runbook](../docs/guides/operator.md) | Whoever runs the server | Deploying, upgrading, backing up, troubleshooting |
| [Platform Admin Guide](../docs/guides/platform-admin.md) | Platform owner | Onboarding tenants, publishing app versions, offboarding |
| [Client Admin Guide](../docs/guides/client-admin.md) | Client's tenant admin | Managing users, groups and files through the API |
| [API Integration Guide](../docs/guides/api-integration.md) | Client developers | Integrating an app with the API |
| [Demo Guide](../docs/guides/demo.md) | Developers presenting to a client | Seeding demo data and walking a client through tenants, groups and who sees which users |
| [Database and CLI Guide](../docs/guides/database.md) | Maintainers and operators | Learning what each table is for, the CLI workflow, which routes need a login, and how tenants share or split databases |

## How to use

1. Read `rules/00-must-follow.md` and `rules/10-secrets-env.md`.
2. Pick the skill that matches the task and follow its steps in order.
3. Check `plans/current-phase.md` so you do not work on anything outside the phase.
4. When done: run `make fmt vet test-race`, then update the plan if anything was completed.

## Maintaining this folder

- One file per topic, short (under ~120 lines), containing real commands and examples.
- New rules that come out of a bug or review: add them to `rules/`, not just to chat.
- Do not put secrets, tokens, or env file contents here.
- A change that alters behavior described in `docs/guides/` must update those guides (English and `.id.md`) in the same pull request.
