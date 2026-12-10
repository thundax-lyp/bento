# 提交规则

本规则适用于 Bento 的本地 Git 提交，规定授权、提交范围和提交前检查。PR 交付与合并见 [PR 规则](PR-RULES.md)。

## 授权与边界

- 修改和验证默认留在工作区。收到提交授权后，仅暂存并提交本轮获准的范围。显式调用 [评论修复 Skill](../../.agents/skills/bento-codex-comment-fix/SKILL.md#调用与授权) 授权验证通过后在当前任务分支提交本次修复，并按 Skill 的条件快进推送。创建本地或远端分支、创建 PR、合并和历史改写须另获明确授权。
- 一个提交表达一个可独立解释和验证的变更。同一行为所需的代码、契约、配置、文档与适用测试一起提交。可独立验证和回滚的变更可拆分。
- 保留用户已有改动。提交范围排除无关格式化、IDE 文件、临时输出和本地凭据。

## 提交说明与检查

- 标题格式为 `Type(scope/module): <行为变化或工程结果>`。常用类型为 `Feat`、`Fix`、`Docs`、`Test`、`Refactor`、`Build`、`Chore`、`Revert` 和 `CI`。Type 按上述大小写书写，scope 与 module 使用英文小写，scope/module 从下表选择。
- 提交前核对 checkout、分支、待提交的完整 diff 和文件范围，执行 `npm run check`。涉及行为或部署时补做相应验证和文档同步。
- 修改已提交历史需要用户明确授权。保留已发布历史和用户工作区；远端更新遵守分支保护。

## Scope 登记

`scope` 表示工程类别或仓库领域，`module` 表示该类别下承担变更职责的具体工程或功能。工程结构与部署关系见[整体设计](../30-designs/BENTO-DESIGN.md#工程边界与目录)。

| Scope      | Module              | 目录与适用范围                                                                                                                   |
| ---------- | ------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `apps`     | `bento-server`      | `apps/bento-server/`，含模块声明、启动入口及其内部包。包括门户、OIDC、Gateway、Workspace、平台状态存储和内部 Provider adapters。 |
| `deploy`   | `dsh`               | `deploy/images/dsh/`，包括沙盒镜像、上游 DSH 版本、启动与运行配置。                                                              |
| `packages` | `dsh-web-extension` | `packages/dsh-web-extension/`，仅在插件工程实际建立后用于该插件及其测试。                                                        |
| `deploy`   | `cluster`           | `deploy/kubernetes/`，包括平台与各 Provider 的集群部署清单、环境装配和部署流程。                                                 |
| `docs`     | `requirements`      | `docs/10-requirements/`，包括产品范围、业务规则和独立的验收要求调整。                                                            |
| `docs`     | `design`            | `docs/30-designs/`，包括独立的组件、接口、部署和时序设计调整。                                                                   |
| `repo`     | `governance`        | `docs/00-governance/`、`AGENTS.md`、`.agents/skills/` 和 PR 模板，负责规则、文档路由与协作流程。                                 |
| `repo`     | `ci`                | `.github/workflows/`、`scripts/checks/`、`.codex/hooks.json` 和 `scripts/hooks/`，以及仓库级格式化和检查工具配置。               |

- 模块行为和配套测试、契约、文档统一使用该模块的 scope/module。单独修改整体需求或设计时，分别使用 `docs/requirements` 或 `docs/design`。
- 每个标题使用一组 scope/module。必须一起交付的跨模块变更使用主要负责该行为的模块，并在提交正文或 PR 中说明关联范围。可独立验证和回滚的模块变更分别提交。
- 新增可独立维护的工程时在所属 scope 下登记 module，优先采用稳定的目录名。内部包沿用所属工程的 scope/module。
- 示例：`Fix(apps/bento-server): 修正 Kubernetes 创建结果对账`、`Fix(deploy/dsh): 修正沙盒启动配置`、`Docs(docs/design): 更新部署拓扑`。
