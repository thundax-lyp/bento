# BEN-04-01 与 BEN-05-01 停止后重开及原路径复用

2026-12-10 记录 BEN-A02 门户停止与重开。变更基线为 `eaf4749`（#60）。当前本地回归和历史隔离双集群证据按各自版本记录。

## 版本与验证条件

保存记录的 [PR #61](https://github.com/thundax-lyp/bento/pull/61) 最终候选为 `dc8a472e5d62`。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 证据

| 断言                                             | 历史隔离实测                                                                                                                                                                | 当前变更和复测                                                                                                                                                                                                                 |
| ------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 用户确认停止，等权威状态确认后重开               | #44 的 `b84d3dc` 通过双集群实际 HTTPS 与签名 OIDC 登录、接口 stop 和门户 open。旧 WebSocket、旧会话及未兑换票据被撤销。                                                     | 门户显示可能中断 DSH 的确认，使用 stop 回执查询原操作。操作成功后从 Workspace 摘要回读。门户脚本测试覆盖取消、关停期间禁用重开、确认后打开、停止与释放视图以及丢失回执时重用同键。                                             |
| 旧实例停止写入，原卷保留，后端只发布确认的新绑定 | #44 核对原 Pod UID 的 CRI 停止、CSI 卸载、原 PVC/PV UID、重开 Pod UID 及 PostgreSQL。                                                                                       | 隔离 PostgreSQL 复测在确认前拒绝 open，保留原绑定与入口关闭状态，拒绝错卷、未知和并发结果，仅接受确认的新绑定。浏览器复跑入口额外要求关停后原 RWOP PVC/PV 仍为 Bound 且命名空间内零个 Pod 以可写方式引用原卷，重开后仅有一个。 |
| 新 DSH 会话从原路径读到同一内容                  | #44 的 PDF 原路径读回 SHA-256 一致。#53 合入提交 `3c4ca0e` 收录基于 `8fe26d4` 的双账号浏览器证据，停止重开后按文件名和路径定位，读回会话及 Pod 均为新身份，原 PVC/PV 保留。 | 本轮复用 PDF 上传、查找和 DSH 读回入口。当前 PDF 宿主与验收辅助测试覆盖原路径、内容校验、旧实例及不同 PVC 拒绝。                                                                                                               |

证据来源见 [#44 双集群验收](https://github.com/thundax-lyp/bento/pull/44)、[#53 浏览器验收](https://github.com/thundax-lyp/bento/pull/53)和[双账号结果](BEN-05-05-PDF-IMPORT-PATH-REUSE-VERIFICATION.md)。

对照历史提交与本轮基线，计算关停和重开 Provider 的实现、节点观察器及存储配置沿用原路径。首次分配的 Kubernetes 查询与对账、撤权和成员退出条件、Gateway 会话撤销及 PDF 查找有后续变化。当前 Go 竞态回归覆盖 Provider 查询、关停回执、Gateway 及重开的状态和绑定，PDF 当前版本另跑宿主与辅助脚本测试。实际 CRI、CSI 和新 DSH 会话证据仍按历史部署和版本引用。

## 本地复测

- `npm run check` 检查 Go 格式、静态检查、测试和文档格式。
- `node --test scripts/acceptance/ben-02-02-portal.test.mjs deploy/images/dsh/pdf-import/host.test.mjs scripts/acceptance/ben-a02-pdf.test.mjs` 共 22 项通过。门户测试执行实际页面脚本，HTTP 使用替身。
- 在本次实验临时 PostgreSQL 17 上，设置 `BENTO_WORKSPACE_TEST_DATABASE_URL` 后运行 `go -C apps/bento-server test -race -count=3 ./...`，各包通过。环境专用测试按各自前置条件选择运行。数据库与端口在结束后回收。
- `node --check` 检查三个修改的浏览器验收和 Kubernetes 观察脚本。

## 双集群复跑

按 [双集群 HTTPS 正常路径](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-双集群-https-正常路径复测)准备独立测试身份、测试 PDF、可信观察器和只读 Kubernetes 观察身份。使用[同一配置模板](../../../scripts/acceptance/ben-a02-normal-path.example.json)，观察命令使用当前提交的[观察脚本](../../../scripts/acceptance/ben-a02-kubernetes.mjs)。本场景固定执行 stop。使用新的证据文件路径。

```sh
node scripts/acceptance/ben-a01.mjs --stop-reopen <browser.json> <new-evidence.json>
```

1. 通过门户进入原生 DSH Web，导入 PDF，核对保存路径、校验值、Workspace、Pod UID、PVC/PV UID 和 DSH Home 挂载。
2. 保持原 DSH 会话在线，从门户点击停止并确认。核对旧 WebSocket、会话和未兑换票据均失效，stop 操作成功且门户从 Workspace 摘要显示「Workspace 已停止，原文件保留」。
3. 重开前独立核对原 Pod CRI 停止、CSI 卸载回执，原 PVC/PV 仍绑定且无可写引用 Pod。门户打开后核对同 Workspace 和原 PVC/PV、新 Pod UID、唯一可写引用 Pod。现场数据库只读核对当前绑定实例、版本及卷与观察结果一致。
4. 在新入口按文件名及原完整路径查找，在新 DSH 会话读取原路径并核对 SHA-256。保存证据后按资源清单回收本次实验测试资源。

本轮以现有隔离证据和本地复测完成实现取证。当前候选的双集群浏览器入口尚未联合复跑。两条需求的目标验收仍受阻，恢复条件为有核准的 HTTPS、OIDC、Kubernetes 网络及可信运行时与 CSI 观察环境，且取证连接能保护凭据。
