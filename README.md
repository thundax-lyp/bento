# Bento

Bento 是一个独立的 Agent 托管平台工程。当前代码提供 Go 开发骨架和基础 CI。产品范围与验收见 [需求索引](docs/10-requirements/INDEX.md)，待实现方案见 [设计索引](docs/30-designs/INDEX.md)。

## 本地开发

安装 Go 1.25.3 或更新版本，以及 `.node-version` 指定的 Node.js 版本。在仓库根目录执行：

```sh
npm ci --ignore-scripts
npm run dev
npm run check
```

`npm run format` 用于格式化仓库中的 Markdown、YAML 和 JSON。

| 目录                    | 用途                                              |
| ----------------------- | ------------------------------------------------- |
| `apps/bento-server/`    | 当前用于验证 Go 工具链的入口                      |
| `scripts/`              | 按功能存放 Node.js 脚本，如 `checks/` 和 `hooks/` |
| `docs/00-governance/`   | 仓库治理约定                                      |
| `docs/10-requirements/` | 整体产品需求与验收                                |
| `docs/20-interfaces/`   | 接口契约                                          |
| `docs/30-designs/`      | 平台设计、部署拓扑和业务时序                      |
| `docs/40-readiness/`    | 实现状态和验收证据                                |
| `.agents/skills/`       | 仓库协作技能                                      |
| `.github/workflows/`    | GitHub Actions 基础检查                           |

## 本地配置

[.env.example](.env.example) 是运行配置模板。当前 Bento Server 没有运行环境变量，模板与本地 `.env` 仅含注释。新 checkout 可用 `cp -n .env.example .env` 初始化本地配置。凭据留在 Git 忽略的本地文件、密钥链或运行时注入。

Codex 的项目 hook 位于 `.codex/hooks.json`。受信项目中的 hook 经信任后，会在 `apply_patch` 完成时格式化该补丁涉及的 Markdown、YAML 和 JSON。其他编辑可以运行 `npm run format`。

旧项目和历史见 [bento-legacy](https://github.com/thundax-lyp/bento-legacy)。
