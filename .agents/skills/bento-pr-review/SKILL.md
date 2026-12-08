---
name: bento-pr-review
description: 审阅 Bento 的 GitHub PR 或候选分支，核对范围、实际行为与验证证据。
---

# Bento PR 审阅

1. 核对仓库、目标分支与待审提交 SHA。按仓库 PR 规则审阅完整 base/head diff。
2. 从 `AGENTS.md` 进入适用的需求、设计和治理文档。对照交付范围检查正常入口、依赖、失败路径及当前阶段的验收边界。
3. 运行适用检查并记录结果。每条发现给出文件、行号、触发条件和影响。已有 CI 的结果对应到相同提交。
