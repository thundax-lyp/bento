---
name: bento-development
description: 初始化 Bento 独立 checkout、核对本地环境并执行仓库基础检查。
---

# Bento 开发

1. 确认当前仓库的远端、分支和工作区状态。旧项目的远端仓库名为 `bento-legacy`。
2. 从仓库根目录读取 `README.md` 和 `ENVIRONMENTS.example.md`。有环境相关问题时再读取本地 `ENVIRONMENTS.md` 的相关部分。
3. 使用 `go.mod` 中的 Go 版本，运行 `./scripts/check.sh`。更改工具链或命令后，同步核对本地入口与 CI。
