# PR 规则

本规则适用于 Bento 的 GitHub PR，规定分支交付、验证、审阅和合并。仓库级授权见 [AGENTS.md](../../AGENTS.md)，本地提交见 [提交规则](COMMIT-RULES.md)。

## 交付与主分支

- 开发改动通过分支与 PR 进入 `main`。一个 PR 描述一个可验收的交付目标，可包含多个符合 [提交规则](COMMIT-RULES.md) 的提交。
- `main` 的 GitHub 保护要求通过 PR 合入、GitHub Actions 的 `check` 通过，禁止强推与删除。最低审批人数以实际 Ruleset 为准。变更 CI 或保护规则时核对所要求的检查名称。
- 分支命名默认使用 `codex/` 前缀。推送和发布 PR 的授权边界见[提交规则](COMMIT-RULES.md#授权与边界)。对外评论须获用户授权，显式调用 [评论修复 Skill](../../.agents/skills/bento-codex-comment-fix/SKILL.md#调用与授权) 的授权范围见该 Skill。对远端写入后回读受影响资源。

## 描述与验证

- PR 标题沿用提交标题格式。使用 [PR 模板](../../.github/pull_request_template.md)，说明行为变化、影响范围、适用的需求场景、验证证据和未覆盖范围。跨模块变更说明共同交付原因及额外验收。
- 必需 `check` 在 PR 新建、推送新提交、重开或编辑时检查标题的 Type 大小写、已登记的 scope/module、分隔符和非空描述。
- 基础验证见 [提交规则](COMMIT-RULES.md#提交说明与检查)。涉及用户、授权、Workspace 生命周期或恢复时，记录对应运行证据和验收阶段。Draft 明确剩余工作与风险。
- CI 的必需 `check` 按变更路径选择步骤。文档与技能说明执行格式检查，Bento Server 工程执行 Go 检查。共用工具链、workflow 或未知路径触发全量检查。具体映射见 [CI 分流脚本](../../scripts/checks/ci-scope.mjs)。
- 审阅基于 merge base 检查完整 diff。反馈写明触发条件、可观察影响和相关代码。处理适用的审阅反馈后，对受影响行为重新验证。

## 合并与收口

- 合并前核对当前 PR HEAD 的必需 CI、审阅结果和合并状态。 Codex 审查的证据和收口要求见 [AGENTS.md](../../AGENTS.md#codex-review)。解决冲突或更新候选提交后复验受影响范围。
- `main` 的 GitHub Ruleset 要求所有 PR 审阅线程均标记为已解决（resolved）。只要还有未解决的审阅线程，即使必需 CI 已通过，也禁止合并。
- 获得合并授权后，按实际保护规则合并，并回读确认结果。涉及 RUNBOOK 时记录验收和交接证据。
