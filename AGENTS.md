# Bento 仓库协作约定

- 各任务使用独立的 Git clone。使用用户指定且已核实的 checkout，避免复用旧 Bento 的执行或部署目录。
- 机器专属信息见本地 `ENVIRONMENTS.md`（如存在），填写方式见 [环境文件填写指引](ENVIRONMENTS-GUIDE.md)。运行环境变量见 `.env.example`，工具版本和开发命令见环境文件填写指引所链接的仓库配置。
- 仓库自有的开发、检查、部署和 Agent hook 脚本统一使用 Node.js ESM（`.mjs`），按功能放在 `scripts/<用途>/`，如 `scripts/checks/` 和 `scripts/hooks/`。
- 仓库协作技能位于 `.agents/skills/`。

## Git 分支与授权

- 禁止为任何任务创建 Git worktree。所有仓库变更都在任务分支上进行，开始编辑前先确认已切换到对应分支。禁止直接在 `main` 上修改文件或提交。
- 提交、推送、创建 PR 和合并是独立操作，每项都须有用户明确授权。一次请求可以明确授权多项操作。显式调用 `$bento-codex-comment-fix` 即授权在当前任务分支本地提交本次已验证的修复。
- 「上传到 Git」授权推送，不等于授权创建 PR。创建 PR 和合并各须明确授权。

## 文档路由

README 面向人类读者。仓库文档中的所有链接均不得以 README 为目标，应直接链接到维护该内容的规范、配置或索引。

Agent 按任务从这里进入对应目录：

- [需求索引](docs/10-requirements/INDEX.md) · 产品行为、交付范围与验收。
- [接口索引](docs/20-interfaces/INDEX.md) · 请求、应答和跨模块调用契约。
- [设计索引](docs/30-designs/INDEX.md) · 系统结构、接口、时序和部署。
- [治理索引](docs/00-governance/INDEX.md) · 文档、提交和 PR 规则。
- [Readiness 索引](docs/40-readiness/INDEX.md) · 核对实现状态、验收证据与未覆盖范围。
