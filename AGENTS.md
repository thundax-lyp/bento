# Bento 仓库协作约定

- 各任务在所属项目的 checkout 中操作。用户指定 checkout 时，先核实路径与仓库，再开展工作。
- 机器专属信息见本地 `ENVIRONMENTS.md`（如存在），填写方式见 [环境文件填写指引](ENVIRONMENTS-GUIDE.md)。运行环境变量见 `.env.example`，工具版本和开发命令见环境文件填写指引所链接的仓库配置。
- 仓库自有的开发、检查、部署和 Agent hook 脚本统一使用 Node.js ESM（`.mjs`），按功能放在 `scripts/<用途>/`，如 `scripts/checks/` 和 `scripts/hooks/`。
- 仓库协作技能位于 `.agents/skills/`。

## Git 分支与授权

- 禁止为任何任务创建 Git worktree。所有仓库变更都在任务分支上进行，开始编辑前先确认已切换到对应分支。禁止直接在 `main` 上修改文件或提交。
- Git 和 GitHub 写操作须有用户授权。用户显式调用 Skill 时，即授权该 Skill 明确列出的操作和范围。仓库规则本身不授予操作权限。
- 显式调用 [评论修复 Skill](.agents/skills/bento-codex-comment-fix/SKILL.md#调用与授权) 授权处理指定 PR 的审阅意见，包括本地提交、向当前分支已有 PR 快进推送、reaction、回复和关闭已处置的线程。创建本地或远端分支、创建 PR、删除评论、改写历史和合并须另获明确授权。
- 「上传到 Git」授权推送，不等于授权创建 PR。创建 PR 和合并各须明确授权。

## Codex Review

- Codex 审查意见、审阅摘要中的 findings 和处置回复使用中文。代码标识、命令、错误码及引用的原文保留原样。发起可附带说明的审查请求时，明确要求使用中文。
- 每个 PR 合并前都须核对当前 HEAD 的明确 Codex 审查结论和必需 CI。以可追溯到该 HEAD 的 review、审阅摘要和 findings 为依据。Reaction 只有能明确对应当前 HEAD 时才可作为证据。推送新提交后重新核对新 HEAD。
- 审查跟进期间可约每 60 秒检查一次。确认当前 HEAD 尚未触发审查且已获授权时，可发起一次审查请求。👀 表示审查仍在进行。未触发、在途、读取失败或额度不足均保持待审。观察期限届满时报告 PR、HEAD、最近状态和恢复条件，合并门槛继续有效。
- 逐项处理未解决的 Codex 审查线程和尚未处置的审阅摘要 findings。用户显式调用 [评论修复 Skill](.agents/skills/bento-codex-comment-fix/SKILL.md) 后，按其流程记录已验证的修复、有依据的拒绝或暂缓原因。拒绝的线程在回复依据并确认已关闭后计为收口，无须再等赞同 reaction。暂缓、待决和未确认关闭的线程仍待处理。
- 按 [PR 规则](docs/00-governance/PR-RULES.md#合并与收口) 核对远端门禁和合并授权。发起审查请求须获授权。评论处置按显式调用的 Skill 授权范围执行。

## 文档路由

README 面向人类读者。仓库文档中的所有链接均不得以 README 为目标，应直接链接到维护该内容的规范、配置或索引。

Agent 按任务从这里进入对应目录：

- [需求索引](docs/10-requirements/INDEX.md) · 产品行为、交付范围与验收。
- [接口索引](docs/20-interfaces/INDEX.md) · 请求、应答和跨模块调用契约。
- [设计索引](docs/30-designs/INDEX.md) · 系统结构、接口、时序和部署。
- [治理索引](docs/00-governance/INDEX.md) · 文档、提交和 PR 规则。
- [Readiness 索引](docs/40-readiness/INDEX.md) · 核对实现状态、验收证据与未覆盖范围。
