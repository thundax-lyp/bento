---
name: bento-development
description: 初始化 Bento 独立 checkout、核对本地环境并执行仓库基础检查。
---

# Bento 开发

1. 确认当前仓库的远端、分支和工作区状态。旧项目的远端仓库名为 `bento-legacy`。
2. 从仓库根目录的 `AGENTS.md` 进入任务相关文档。环境配置按 `AGENTS.md` 的入口查阅。
3. 按本地开发说明准备 Go 和 Node.js，安装锁定的检查依赖后运行 `npm run check`。更改工具链或命令后，同步核对本地入口与 CI。
