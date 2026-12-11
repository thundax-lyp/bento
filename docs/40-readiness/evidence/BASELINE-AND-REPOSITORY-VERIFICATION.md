# Bento 基线与仓库检查证据

历史基线与治理检查用于追溯已验证的行为，业务验收状态见[当前 Readiness](../CURRENT-READINESS.md)。

## 历史验收记录

截至 2026-12-10，核对的主干基线为 `ea9a4c2`（[#73](https://github.com/thundax-lyp/bento/pull/73)）。该基线包含隔离双集群的浏览器路径、平台与状态库切换、管理断路、Workspace 生命周期对账及运营处置。各用例按实际验证版本及环境记录。

2026-12-09，Bento Server 的配置启动基线为 `1dc3e45`，包含 [门户、Workspace 与 DSH 网关装配](../../../apps/bento-server/main.go)。`npm run check` 与 PostgreSQL 17 下的全包竞态测试通过。用隔离 Keycloak 26.8.2、实际 Server 进程、Kubernetes 命令替身和 DSH HTTP 替身验证了双用户隔离、一次性入口、代理转发及登出断连。[验证记录](https://github.com/thundax-lyp/bento/pull/9)

- **PR 标题校验（2026-12-09）。** `node --test scripts/checks/pr-title.test.mjs` 的 14 项用例通过。PR #6 和 #7 的历史标题被拒，修正后的标题通过。已核对工作流仅对 PR 运行标题校验，`main` push 保留原检查。GitHub Actions 在 PR 新建和标题修改后均运行了标题检查步骤并通过。这项检查属于仓库治理，业务验收计数不变。 [标题校验回归测试](../../../scripts/checks/pr-title.test.mjs) · [必需检查工作流](../../../.github/workflows/checks.yml) · [新建 PR 运行](https://github.com/thundax-lyp/bento/actions/runs/48254129835) · [标题修改后运行](https://github.com/thundax-lyp/bento/actions/runs/48254171392)
