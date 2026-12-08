# Bento

Bento 是一个独立的 Agent 托管平台工程。当前仓库提供开发骨架，平台设计待讨论。

## 本地开发

安装 Go 1.25.3 或更新版本。在仓库根目录执行：

```sh
go -C apps/bento-server run .
./scripts/check.sh
```

| 目录 | 用途 |
| --- | --- |
| `apps/bento-server/` | 当前用于验证 Go 工具链的入口 |
| `scripts/` | 本地与 CI 共用的检查脚本 |
| `docs/00-governance/` | 仓库治理约定 |
| `.agents/skills/` | 仓库协作技能 |
| `.github/workflows/` | GitHub Actions 基础检查 |

机器特有的开发信息使用 [环境说明模板](ENVIRONMENTS.example.md)。旧项目和历史见 [bento-legacy](https://github.com/thundax-lyp/bento-legacy)。
