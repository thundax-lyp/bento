# BEN-05-09 DSH 数据挂载与重连

本轮验证 BEN-A04 的开发阶段。C 线基线为 `468b598559013c4463d4d23b78ba18d4c5412ebd`，任务分支为 `codex/ben-05-09`。需求约定关页保持计算运行，显式停止提示执行风险，恢复时原 DSH Home 随原卷挂载。停止和重开通过实际门户、Server、Gateway 和 Kubernetes Provider 执行。[需求](../../10-requirements/BENTO-REQUIREMENTS.md) · [生命周期接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md) · [写入权回收判定](../../30-designs/BENTO-SERVER-DESIGN.md#写入权回收判定)

## 环境和复跑入口

1. 使用本轮独占的 Docker Desktop Linux arm64 网络 `bento-c-ben0509` 和三个同名前缀容器，按[节点失联实验](BEN-05-04-NODE-PARTITION-VERIFICATION.md#环境与执行入口)安装 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1。健康节点 `bento-c-ben0509-healthy` 运行 Sandbox 控制器，写入节点 `bento-c-ben0509-writer` 运行 CSI。控制面容器为 `bento-c-ben0509-api`，可通过 `--disable=metrics-server` 省去与场景无关的聚合 API。创建写入容器时将 `--hostname` 设为节点名，供可信观察器复核。建立同名工作负载命名空间、`bento-c-ben0509-evidence` 和 `bento-c-ben0509-rwop` StorageClass，使用 `Immediate`、`Retain` 和 `ReadWriteOncePod`。
2. 使用[仓库镜像定义](../../../deploy/images/dsh/Dockerfile)构建 `bento-c-ben0509-dsh:rc5`，导入写入节点的 containerd。将现有 `cmd/hostpath-fence` 编译为 Linux arm64 二进制，放入写入节点的 `/tmp/ben0509-fence`，节点侧的观察 kubeconfig 放在 `/tmp/ben0509-kube`，API 指向该节点本地转发器 `https://127.0.0.1:6444`。
3. macOS 宿主机通过写入节点上的 BusyBox `nc` 连接 Provider 复核得到的确切 Pod IP。将 `rancher/mirrored-library-busybox:1.36.1` 的 arm64 `/bin/busybox` 和 `/lib` 下的 `ld-linux-aarch64.so.1`、`libc.so.6`、`libm.so.6` 和 `libresolv.so.2` 放入写入节点的 `/tmp/ben0509-relay`。Chromium 通过限定测试域的回环 HTTPS 隧道进入实际门户和 DSH Web，浏览器仅在该隔离上下文接受测试证书。使用签名测试 OIDC、独占 PostgreSQL 17 数据库和独占 Kubernetes 配置。
4. 从仓库根执行以下测试。每轮使用空工作负载和回执命名空间。测试会建立并清理 PostgreSQL schema，并在退出时解除本轮注入的网络隔离。

```sh
BENTO_BEN0509_KUBECONFIG=<独占 K3s kubeconfig> \
BENTO_AUTH_TEST_DATABASE_URL=<独占 PostgreSQL DSN> \
BENTO_TEST_PLAYWRIGHT_MODULE=<playwright-core/index.mjs 绝对路径> \
go -C apps/bento-server test -run '^TestNativeDSHReconnectKubernetes$' -count=1 -v ./internal/server
```

## 验收边界

- [BEN-10-01](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md) 在 `6433f8394451` 基线上用原生 DSH 0.2.2-rc.5 写入、以原卷读回历史、附件和配置。其 PVC/PV 属于销毁场景。[BEN-A02](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md) 提供原卷重开及 PDF 读回证据。此处在新绑定上重新建立合成数据。
- [BEN-05-04](BEN-05-04-NODE-PARTITION-VERIFICATION.md) 在 `8901f5147001` 基线上使用实际 CRI、CSI 和 Bento Provider，证明节点失联期间原端仍有写入权。此处使用同一故障切点和 fence 观察器复跑，从原生 DSH Web 读回历史与配置，并核对原卷上附件字节。
- HostPath 只覆盖旧节点通信恢复后在同节点重挂。核准 A04 部署的真实故障域、目标 CSI 跨节点重挂、恢复时限以及生产模型访问仍待验收。

## 2026-12-11 实测

12:39（北京时间），候选的完整复跑通过，用例用时 173.34 秒。运行的是基线上的 Bento Server 与本 PR 的验收代码。PostgreSQL 为 17.11，Playwright 为 1.66.0，Chromium 为 160.0.8195.19。三个 Pod 均实测 DSH `0.2.2-rc.5`，使用 arm64 镜像 ID `sha256:9b1acf2750586c60b49b8e104b3bcb65490cc1a8b7f654982317adc896273012`。

| 阶段           | 观察结果                                                                                                                                                                                                     |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 初次进入       | 门户登录后，Gateway 兑换返回 `303`，原生首页返回 `200`，mux 升级返回 `101`。浏览器通过原生 DSH Web RPC 创建会话、上传附件、提交提示并保存主题配置。                                                          |
| 关页后重进     | 关掉唯一标签页，Workspace 保持 `ready`，无关停操作。门户重新兑换入口，仍是同一 Pod 和原 PVC/PV。                                                                                                             |
| 显式停止       | 门户显示「可能中断正在运行的 DSH 任务」。取消后同一 Pod 保持就绪。确认后停止操作 `202`，CRI 停止和 CSI 卸载回执匹配原 Pod 与卷，确认后原 Pod 已退出且没有工作负载 Pod，重开得到新 Pod。                      |
| 节点失联       | 只阻断写入节点到控制面的 6443 流量。写入节点为 `Ready=Unknown`，健康节点仍为 `Ready=True`。用户停止后保持 `pending_confirmation`，没有新回执，原 Pod 仍在 CRI 运行。重开返回 `409`，Gateway 授权返回 `404`。 |
| 节点恢复后重开 | 恢复通信，确认 CRI 停止且 CSI 卸载后才重开。第三个 Pod 挂载原 PVC/PV。完整测试只产生两次经用户确认的关闭操作。                                                                                               |

每次重进均再次通过 HTTPS 进入原生 DSH 首页并升级 mux。原生 `session/events` 返回原会话提示和附件 ID，`settings/describe` 返回原配置，新页面应用了原主题字体字段。原附件经 Pod 挂载路径读回 SHA-256。历史取证来自浏览器内的原生 DSH Web RPC，侧栏打开历史会话和浏览器下载附件仍待单独验证。

| 对象                      | 实测标识                                                                        |
| ------------------------- | ------------------------------------------------------------------------------- |
| Workspace ID              | `a2d2fc03-449d-4d79-af96-fd2a23fea8e8`                                          |
| 初次及关页重进 Pod UID    | `8423c377-da25-486a-8332-b3d650bcc679`                                          |
| 显式停止后 Pod UID        | `51808da1-7310-46ef-a2b3-59dfdac87ab4`                                          |
| 节点恢复后 Pod UID        | `d84001ee-9e8b-45d4-b6a6-4061b7d875ef`                                          |
| 全程同一 PVC UID / PV UID | `5085d049-71c5-4309-a59d-2be86d948d3d` / `4638794b-f23a-4ff3-9a42-5a578cb72ad5` |
| 两次关停操作 ID           | `e10bf986-9cef-43f0-ba2f-1948e785e08a` / `d3353572-8ec6-47ee-8b49-411f2a1b4694` |
| 同一附件 SHA-256          | `76dd94b42a771bf048ab6df6f4241a563f33bac332cfff0c061d2e5811df494d`              |

## 隔离清理回归

2026-12-11，在新的工作负载和回执命名空间启动同一联验。等待独占写入节点的 `iptables -w -S OUTPUT` 出现本次唯一 `ben0509-` 标签，通过脚本名和本轮 kubeconfig 确认 Node 子进程后对该进程执行 `SIGKILL`。Go 用例收到 `signal: killed` 后，以独立超时移除并回读该规则。再次在节点执行 `iptables -w -S OUTPUT` 确认标签消失，控制面记录写入节点保持 `Ready=True`。

12:49（北京时间），含父进程清理的完整联验在新 Workspace `97589d51-7251-4264-8c46-b86c54089ca2` 上通过，用时 155.48 秒。Pod UID 依次为 `7af7b325-3e0d-477c-a3f0-288cf3373829`、`b63e548e-a809-49a4-a7df-4260565aeda5`、`e63cda9a-a8a9-4298-ad62-2bd1cfbf37ec`。共同 PVC/PV UID 为 `72a78aa2-0bd3-4846-b813-2d84bb3a4536` / `b705f69e-8d81-4e52-a0f6-5b6e496b5fe1`。各 Pod 的 DSH 版本均为 `0.2.2-rc.5`，同一附件 SHA-256 为 `b401c5e1e8da802b0d8199abc41885117af339a13103670c64d7597b76d70395`。

## 历史验收记录

2026-12-11，BEN-05-09 通过隔离 HTTPS、Chromium 和原生 DSH 的关页、显式停止及节点恢复联验。关页重进复用原 Pod。两轮可信关停后，新 Pod 均挂载原 PVC/PV，DSH Web 读回原会话事件并加载持久主题配置，卷上附件摘要一致。A04 核准环境与目标 CSI 跨节点重挂待验收。
