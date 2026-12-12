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

## 2026-12-12 正常释放后恢复已有模型回复

北京时间 13:52:07–13:53:18，C 线在 `e958fc52802ab18737bd10b34f9476c1195c308e` 上完成四项检查。使用本机独立的双 K3s、实际 HTTPS 门户、Keycloak、PostgreSQL、Agent Sandbox 和 HostPath CSI，以及 Chromium 与原生 DSH `0.2.2-rc.5`。按 [BEN-03-01 的本机复跑方法](BEN-03-01-NATIVE-DSH-VERIFICATION.md#复跑) 部署 [#126](https://github.com/thundax-lyp/bento/pull/126) 的确定性流式模型夹具。复用 `9f684b3` 构建的 Bento Server 和 DSH 基础镜像，`git diff --exit-code 9f684b3 e958fc5 -- apps deploy package-lock.json` 通过。前后两只 Pod 实际运行的派生镜像 ID 均为 `sha256:e62498d3bb23f3aa1e405047865f1697fd9f183522db5f2f4b89797a0003f765`。

1. 复用 [A01 浏览器入口](../../../scripts/acceptance/ben-a01.mjs) 和 [只读 Kubernetes 观察器](../../../scripts/acceptance/ben-a02-kubernetes.mjs)，以 C 线专用 Alice 账号经门户打开 Workspace。浏览器看到入口申请 `200`、票据兑换 `303`、原生首页 `200` 和 mux 升级 `101`，加载 7 个脚本及样式资源。观察器核对绑定的 RWOP PVC、PV、就绪 Pod 及持久 DSH Home。
2. 在原生 DSH 页面内通过 `session/create` 和 `session/prompt` 创建唯一会话并提交带唯一标记的提示。等 `session/events` 出现原提示、固定回复首段标记与最后一个文本增量后，计算返回事件 JSON 的 SHA-256。
3. 从门户点击「释放计算资源」，核对并接受可能中断 DSH 任务的提示。请求返回 `202`，操作进入 `succeeded`。C 线节点观察器发布匹配原 Pod UID、PVC/PV 和本次操作的 CRI 停止及 CSI 卸载回执。只读观察器确认原 Pod 已消失且引用原 PVC 的可写 Pod 数为 0，随后才重开。
4. 关闭原 Chromium 上下文，重新登录并从门户重开。原生入口和 mux 状态与首次一致。只读观察器核对同一 Workspace、PVC UID 和 PV UID，以及不同的 Pod UID。新页面直接查询原会话 ID，未重发提示。提示、回复首段和末段均可读回，整个事件 JSON 的 SHA-256 与释放前一致。

| 对象                      | 实测值                                                                          |
| ------------------------- | ------------------------------------------------------------------------------- |
| Workspace ID              | `7094a03a-9302-49a8-927f-1735280cb62f`                                          |
| PVC UID / PV UID          | `f075cadd-d1ce-41e3-bc04-1887550e5bd2` / `e4aeadaf-2b23-468b-8f2b-9de715a5cdfa` |
| 原 Pod UID / 重开 Pod UID | `79245551-5772-4d06-beef-f4e9095b2207` / `d5f4e2a0-6ac8-4d56-b1e0-a91fcbac688f` |
| 释放操作 ID               | `57a407e1-e8c9-4426-bd3a-023136bb8d1a`                                          |
| DSH 会话 ID               | `session-78bdce08-ab82-4c14-8c6b-814280e15c42`                                  |
| 释放前后事件 SHA-256      | `531fd82bde32ab372e37b97601412e1cb6ebad2e4879d150cc1009ffcbb849c3`              |

本机原件在 `/Volumes/storage/workspace/bento-worker-stacks/c/ben-05-09/`。以下命令在仓库根运行，其中 `run` 指原件目录。该目录的 `reconnect.mjs` 是本轮将上述会话与释放步骤接入 A01 浏览器入口的临时验收脚本，`setup.zsh` 和 `stop.zsh` 记录本线夹具装配及还原。

```sh
PATH="/Volumes/storage/workspace/bento-worker-stacks/c/ben-03-01/bin:$PATH" \
node --env-file=/Volumes/storage/workspace/bento-worker-stacks/c/accounts.env \
  "$run/reconnect.mjs" --native-dsh "$run/config.json" "$run/new-evidence.json"
```

`attempt01.json` 的 SHA-256 为 `b96f103b44820776739712bba6645c92ebb7b2a9c77a70434b063f288d9fea98`，`reconnect.mjs` 的 SHA-256 为 `8f98ca28390ae104d156a3da817db27e97f09ca87aecf8019093b79813088f7e`。

复验后再次正常释放 Alice 的 Workspace，清理操作 `df5f48ca-b286-405e-bc7b-9e7af0412644` 回读为 `succeeded`。已恢复 C 线原有镜像配置、移除夹具服务并正常停机，四只 C 线容器均确认停止后交还联调锁。原件为 `cleanup-release.jsonl` 和 `stack-stop.log`。

本轮补齐隔离环境中正常释放后恢复完整模型回复的证据。关页、显式停止、节点失联、配置与附件仍沿用上文既有验收记录。本轮历史查询通过浏览器内的原生 DSH RPC 完成，原生侧栏的历史选择操作未复测。A04 核准环境、目标 CSI 跨节点恢复及恢复时限、生产模型访问仍待验收。
