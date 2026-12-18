# Bento 整体设计

产品承诺与验收以 [Bento 平台需求](../10-requirements/BENTO-REQUIREMENTS.md) 为准。首批 Kubernetes 的平台服务与部署交付物已落地，当前实现见 [Bento Server 设计](BENTO-SERVER-DESIGN.md)，隔离证据与核准目标的验收状态见 [当前 Readiness](../40-readiness/CURRENT-READINESS.md)。

## 超时设计原则

1. 可影响产品行为的时限须可配置。逐项记录可信起算事件与时钟、到期动作、已有操作是否保留原截止时间、配置生效范围，以及跨副本读取和接手的规则。影响授权和操作状态的截止点由共享持久状态或等效可信来源判定。计时器本身不能证明写入权已回收、资源已删除或数据已交付。
2. 测试与线上分别设计参数。测试配置须能触发相同状态转移与保护规则；线上值按核准拓扑、负载、依赖实测和运营策略确定。产品到期、单次调用取消、后台重试和验收观察期限分别记录。
3. 功能测试为触发单项超时行为的实际等待最多 5 分钟。长保留或令牌期限使用短测试配置、可控时钟或构造时间记录，并验证阈值前、到期和恢复。生产服务目标、持续压测窗口与故障、恢复演练依生产口径单独核准和执行。
4. Readiness 按实际功能验收证据更新；冒烟按测试设计及测试参数验收；预执行按目标生产环境设计及生产参数验收。相应记录均保留核准部署仍缺的证据。

运行配置的 YAML 和 ENV 接入、冲突校验及部署方式见[环境配置指引](../../ENVIRONMENTS-GUIDE.md#运行配置)。时限现状、配置层级、测试控制和待改项见[超时与时间配置盘点](TIMEOUT-AND-TIMING.md)，验收取证见[验收证据规则](../00-governance/VERIFICATION-RULES.md#时间参数与环境验收)。

## 目标与范围

Bento 为登录用户分配独立的 Agent 环境，并通过浏览器交付环境内的原生 DSH Web。用户可以查看自己的环境、打开应用、停止和重新打开环境，以及显式释放环境。

首个后端采用 Kubernetes。第二个后端用 E2B 验证控制面和 Gateway 能否通过同一套 Provider 接口工作。OpenShell 作为第三个后端，验证同一套 Provider 契约能否接入经独立网关和私有隧道提供服务的沙盒。DSH 管理自身的 Session、任务和执行结果，Bento 管理身份、环境归属、访问授权和环境生命周期。旧 Bento 的执行账本、Temporal 和 Worker 协议留待平台需要承诺任务恢复或接管时独立评估。

## 应用与基础设施的验收边界

以下五条原则适用于 Bento 的全部后端和验收场景。

1. **信任基础设施契约。** Bento 以部署环境满足约定的服务契约为前提。基础设施提供方负责验证环境自身的可靠性。Bento 验证适配和调用是否符合契约，无须重复测试 Ceph 的副本修复、Kubernetes 的控制面选主或 PostgreSQL 的复制机制。
2. **验证完整的应用行为。** 覆盖调用成功、明确失败、结果未知以及依赖恢复后的业务结果。核对用户可见状态、授权、数据归属和重试结果。删除请求超时后，Bento 必须锁定原卷并按原操作对账。只有收到匹配原卷的回收证据才能释放额度，重复回执只能入账一次。
3. **选择最小充分环境。** 逐项列出要证明的产品行为和必须观测的结果，选择足以验证该断言的最低复杂度环境。申请更复杂的环境或额外资源前，说明现有环境无法证明哪项行为、原因是什么、新资源能补充什么证据。例如，验证回执迟到后的状态转换可在接口边界控制回执时序。验证同名重建卷的数据未受损，则需要能核对卷身份并读回原有文件的环境。
4. **复用可追溯的验收证据。** 逐项核对相关版本、配置、行为和适用范围。一致时引用原证据并说明沿用依据。版本变化时根据差异确定影响范围，保留未受影响的结论。对受影响的断言、新增交互和组合风险补验。例如，删除和重建各自通过，仍需证明重建后迟到的旧卷回执只作用于原操作。
5. **独立判定生产准入。** 单独核对目标部署前提和基础设施方提供的保障，按核准负载、性能指标和故障范围验证 Bento 的端到端行为与恢复时限。应用功能通过不能代替生产准入。

## 生产部署架构

三种部署共用 Bento 的高可用入口、跨节点服务副本、OIDC 和平台状态数据库。部署时按启用的 Provider 配置连接与凭据，并分别验收。

### Kubernetes 沙盒部署

```mermaid
flowchart LR
    Browser["用户浏览器"] --> Ingress["高可用入口"]
    Ingress --> Bento
    subgraph Platform["Bento 平台集群"]
        Bento["Bento 服务跨节点多副本"]
        State["高可用平台状态数据库"]
        Bento --> State
    end
    Bento -->|"登录与令牌校验"| OIDC["OIDC 服务"]
    subgraph Runtime["Kubernetes 沙盒集群"]
        KubeAPI["高可用 Kubernetes API"]
        Controller["Sandbox 控制器"]
        Entry["沙盒私有服务入口"]
        DSH["各 Workspace 独立的 DSH 沙盒"]
        Volume["跨节点复制的 Workspace 存储"]
        KubeAPI --> Controller
        Controller --> DSH
        Entry --> DSH
        DSH ---|"PVC 挂载到 /workspace"| Volume
    end
    Bento -->|"生命周期 API"| KubeAPI
    Bento -->|"DSH Web 流量"| Entry
```

Bento 使用受限服务身份调用 Kubernetes API 管理 SandboxClaim，通过私有服务入口访问原生 DSH Web。Workspace 由独立 PVC 保存，沙盒启动时挂载到 `/workspace`。验收覆盖两条跨集群路径、节点故障后的卷挂载，以及旧写入端隔离。

### 首批 Kubernetes 生产设计与容量约束

本节对应 [首批 Kubernetes 生产负载与服务目标](../10-requirements/BENTO-REQUIREMENTS.md#首批-kubernetes-生产负载与服务目标)。双集群拓扑已给出管理和应用访问的边界。要支撑生产目标，还需按以下约束选型和定容。节点规格和组件版本须先选定，容量和恢复时间须在选定配置上实测。

#### 容量与请求预算

| 范围           | 设计约束                                                                                                                                                                                                                                  | 待验证                                                                                                             |
| -------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| 沙盒和调度     | 按 20 个运行或启动中的环境、其中 5 个并发打开定容。用实际 DSH 模板的 CPU、内存、临时空间与存储挂载需求计算节点容量，扣除系统和控制器占用。任一沙盒节点失效后的剩余节点应能承载目标负载及恢复所需的调度和挂载。                            | DSH 单实例峰值、卷挂载上限、节点失效后的可调度容量，以及镜像拉取、排队和挂载是否能支撑首次打开与重开的 90 秒 P95。 |
| 平台和入口     | 按 60 条应用长连接，以及 4 个上传和 4 个下载同时运行定容。入口和 Bento 跨节点部署，按单副本或节点故障后的剩余容量校核连接、代理 CPU、缓冲、内存与文件描述符。限制单成员的连接和传输，避免文件流量占满登录、操作受理和状态查询使用的资源。 | 流式传输和缓冲开销、正常峰值及单用户超限时的 3 秒登录与已就绪环境打开、1 秒操作受理与查询目标。                    |
| 传输路径       | 按各方向核准尺寸及样本数计算每小时字节量，按四路并发和时限检查峰值。                                                                                                                                                                      | 分段记录代理、网络与存储的延迟及吞吐。                                                                             |
| 控制面与状态库 | 在事务提交后返回生命周期受理结果，排队、PVC 操作和沙盒就绪异步推进。按混合负载分别观测请求、队列和后端操作耗时。持续保留原操作和分配键，避免告警、重试或恢复放大后端调用。                                                                | 状态库负载、Kubernetes API 限流与队列积压，以及停止和释放所需观测能否在 60 秒 P95 内完成。                         |

#### DSH 与 Pi 补充说明

**长会话和大文件传输都可能推高内存，但需要分开测量。** Bento 的[双成员复验](../40-readiness/evidence/BEN-05-05-NATIVE-DSH-FILES-VERIFICATION.md#共享入口内存实测)使用 DSH 0.2.2-rc.5。两个 Session 创建后才开始采样，首次并发整读 32 MiB 文件时，两个 DSH 主进程 RSS 分别从 412.9、475.7 MiB 升至 654.1、681.4 MiB，Gateway 测试进程从 20.4 变为 20.2 MiB。关页 20 秒后，三进程合计仍比基线高 250.4 MiB。该轮无法量出创建 Session 的成本，也不能仅凭 RSS 判定泄漏。

**DSH 会话历史。** 上游使用 Discussions 接收缺陷报告。[#14594](https://github.com/deepseek-ai/deepseek-harness/discussions/14594) 报告同版 Web 宿主恢复多个大日志后耗尽 V8 堆，[#12706](https://github.com/deepseek-ai/deepseek-harness/discussions/12706) 报告连续创建会话后内存未回落。核对固定版本，恢复时[事件进入会话日志](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/core/session/src/index.ts#L675-L700)，会话还会[缓存派生消息](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/core/session/src/index.ts#L1054-L1077)。[注册表在 detach 时移除会话](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/core/session/src/index.ts#L1328-L1356)。关页、一次对话结束和服务端卸载会话是不同事件。现有证据支持大历史占用内存的风险，尚未证明所有已完成会话都无法回收。

**普通附件上传。** [#10857](https://github.com/deepseek-ai/deepseek-harness/discussions/10857) 涉及第三方上传插件将整文件转为 Base64 后引起浏览器卡死。当前 [session/uploadFileBinary](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/client/file-upload/src/index.ts#L124-L139) 将流交给附件服务，[逐块写盘并计算摘要](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/attachment/attachment-local/src/store.ts#L324-L334)，会话暂存[附件引用与回执](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/client/file-upload/src/index.ts#L255-L270)。五轮正常上传阶段三进程合计最高 1333.3 MiB，包含前序下载后仍驻留的内存。该值不能算作一次上传的分配量，浏览器内存也未计入。

**文件下载。** [#15223](https://github.com/deepseek-ai/deepseek-harness/discussions/15223) 报告 Web 下载整文件缓冲。当前 [workspaceFiles/readBytes](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/api/workspace-files/src/index.ts#L277-L294) 支持范围读取，复验请求未指定范围，走整读分支。[本地文件系统](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/fs/fs-local/src/fsio.ts#L416-L446) 用 Buffer.concat 拼接分块，[HTTP 响应](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/client/connection/src/rpc-host.ts#L382-L391) 再构造 Uint8Array 和 Blob。多个完整缓冲区可能同时存在。[旧镜像探针](../40-readiness/evidence/BEN-08-01-E2B-DSH-MEMORY-VERIFICATION.md#探针定位与验收策略)也观察到逐份增加，但旧版上传扩展和放宽的整读上限不适用于当前容量估算。提高下载上限前应先验证分段读取或流式响应的峰值。

**Pi 的适用范围。** 本轮依赖锁包含 pi-ai 1.10.0，未安装 pi-coding-agent。DSH 的 [Pi 适配器](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/llm/llm-pi-ai/src/adapter.ts#L475-L481) 调用模型流接口。文件复验没有发起模型请求。

- [Pi #10642](https://github.com/earendil-works/pi/issues/10642) 报告嵌入式长会话在压缩后仍保留历史。报告版本 1.1.0 的 SessionManager [恢复时收集日志条目](https://github.com/earendil-works/pi/blob/v1.1.0/packages/coding-agent/src/core/session-manager.ts#L627-L672)，[压缩时追加摘要](https://github.com/earendil-works/pi/blob/v1.1.0/packages/coding-agent/src/core/session-manager.ts#L1261-L1287)，[追加操作保留已有条目](https://github.com/earendil-works/pi/blob/v1.1.0/packages/coding-agent/src/core/session-manager.ts#L1191-L1198)。这解释了模型上下文缩短后历史仍可能驻留，不能用来解释 Bento 本轮 RSS。
- [Pi #9265](https://github.com/earendil-works/pi/issues/9265) 报告流式工具参数反复全量解析。核对本轮版本，[OpenAI 兼容接口](https://github.com/earendil-works/pi/blob/v1.10.0/packages/ai/src/api/openai-completions.ts#L580-L590) 已将增量交给[流式解析器](https://github.com/earendil-works/pi/blob/v1.10.0/packages/ai/src/utils/streaming-json.ts#L452-L489)。解析期间仍累积原始参数文本，结束时执行完整解析。大参数需单独测量。

复验时先测空宿主，再分别测空会话反复创建与卸载、长历史恢复、只上传、只下载。记录活动会话数、历史字节数、各进程 RSS、Node 堆和外部缓冲区、浏览器内存以及空闲后的变化。结合堆快照核对仍在引用历史或文件数据的对象，再判断是否存在持续泄漏。

#### 跨集群访问

- **管理路径**从 Bento 平台集群到沙盒集群的高可用 Kubernetes API。使用专用受限服务身份，校验 API 服务端身份。按实际工作清单限定 Sandbox、存储与就绪观测所需的对象、操作和命名空间。管理路径超时后原操作保持待确认，恢复后核对原键、绑定和副作用。
- **应用路径**从浏览器经平台入口、Bento Gateway 和沙盒集群私有入口到已核实绑定的 DSH Web。目标服务由已验证的绑定解析，仅允许模板声明的端口。管理凭据不用于代理访问。沙盒应用入口不直接暴露给浏览器。按目标环境核对 DNS、TLS、私网连通和网络访问策略，允许流式 HTTP、SSE 和 WebSocket。重连只允许进入仍有效的原绑定。
- **待验证**两条路径的实际部署方式、服务身份和权限、端到端超时、代理缓冲与文件体积上限、单入口节点故障及独立断路影响。如果两条路径共享 DNS、负载均衡或网络依赖，按共同故障点纳入演练。管理路径失联时，已有应用连接能否继续，取决于应用路径仍通且 Gateway 仍能核实授权和绑定。

#### Workspace 存储与恢复

- **容量与保护范围。** PVC 按 Workspace 生命周期保留。容量按已初始化的 Workspace、退出保留卷及未确认回收卷计，运行环境数只用于估算并发挂载和 I/O。若 100 名成员各使用 10 GiB 文件配额，已有约 1,000 GiB 的逻辑文件额度。还需核算 DSH 持久数据、暂存、高可用副本、备份和回收余量。文件配额与底层卷容量分别核算。待验证 StorageClass、绑定方式、复制故障域、容量与吞吐限制。
- **附件容量错误。** [DSH 宿主插件](../../deploy/images/dsh/capacity.mjs) 包装原生附件流写入，只对存储明确报告的 ENOSPC 或 EDQUOT 返回可辨认的容量错误。失败后限时、限量读取剩余请求体，减少未读完时连接重置造成的错误丢失。存储层执行硬上限，Gateway 透传，原生 DSH 继续负责文件和回执。升级 DSH 时按[容量与传输验证](../40-readiness/evidence/BEN-05-05-NATIVE-DSH-FILES-VERIFICATION.md)复核服务接口与返回格式。
- **在线单故障。** 状态记录和已确认落盘文件须在承诺的单故障范围内可从健康节点取得。按事务持久化和文件落盘成功两个边界分别验收 RPO 0。恢复顺序为核对原操作和卷身份、确认旧写入端已停止或隔离、挂载原卷并验证 DSH Web 就绪及原路径文件，再开放路由。以 PVC 绑定成功、释放回执或路由关闭单独判定旧写入权回收均不足，证据要求见 [Server 写入权回收判定](BENTO-SERVER-DESIGN.md#写入权回收判定)。
- **恢复目标与证据。** 仅对 K8S-P03 平台单节点故障后的登录及新请求入口，单服务器 6 VM 功能验收要求 ≤120 秒，三台物理服务器生产验收要求 ≤90 秒，≤60 秒为持续优化目标。其他单故障入口仍须在 60 秒内恢复。受影响 Workspace 的 10 分钟恢复时限独立计量。记录故障发生、健康入口恢复、旧写入权回收、原卷重挂和浏览器读回的时刻。按核准负载分别验证入口、Bento 副本、状态数据库、DNS、OIDC、Kubernetes API、私有 Web 路径、沙盒节点和存储节点。待验证故障域、实际持久化边界、写入权隔离信号和各阶段耗时。
- **备份恢复。** 平台状态与 Workspace 和 DSH 持久数据须能按对应恢复点还原。备份与恢复所需的可信撤权和销毁记录应能独立于待还原快照核对。按 [备份与恢复开放条件](#备份与恢复开放条件) 在隔离环境恢复并复核后开放，单独验收 4 小时 RTO 和 24 小时 RPO。待验证备份位置和故障域、快照一致性、恢复数据规模、可信记录的完整性与实测恢复时间。

#### 部署前须定案

| 决策               | 需要定下来的交付配置                                                                                                                                                                        | 定案后取证                                                                           |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------ |
| 容量与过载         | 节点和副本规格、跨节点布置及故障余量。环境、连接、在途传输的计量点和超限行为。仍占资源或状态未知的环境继续占用相应额度，确认释放后返还。区分产品允许规模、测试配置及基础设施容量。          | 峰值混合负载、并发打开、单用户超限隔离和单节点失效后剩余容量。                       |
| 跨集群访问和身份   | Kubernetes API 与私有 Web 的网络接法、故障域、服务身份和权限、DNS/TLS、OIDC 以及长连接与传输适用的代理配置。定义会话撤权的通知和授权复核周期，通知丢失时仍需满足关闭时限。                  | 独立及共同故障点、已就绪访问、登录、重连、撤权和大文件代理。                         |
| 状态库、存储与恢复 | 状态库提交与切换方案、CSI 和 StorageClass、绑定及回收策略、旧写入端隔离信号、文件成功回执边界。明确备份故障域、平台与文件恢复点如何对应，以及独立撤权和销毁记录的来源、覆盖范围和恢复顺序。 | 单故障已确认数据 RPO 0、原卷重挂、删除和容量回收，以及旧备份恢复后的授权与数据安全。 |
| DSH 版本和文件能力 | 固定版本，核对原生操作与代理一致性。                                                                                                                                                        | 跨成员隔离、容量和实际使用量。                                                       |
| 运营和版本变更     | 明确告警接收人、处置和审计责任，落实取回及销毁授权。定义滚动升级期间的状态库版本兼容、未决操作接手、连接排空和失败回退或前滚条件。                                                          | 权限与审计、长期待确认告警、后端维护、滚动升级和中断演练。                           |

待验证的机制如果无法在候选部署兑现承诺，应回到对应决策重新选型，或提交需求评审调整承诺。验收仍按核准版本记录，不能使用试验性降级结果代替通过证据。

#### 首批 Kubernetes 建议部署配置

下列规格为定容起点，源于 [首批 Kubernetes 生产评审建议](../10-requirements/BENTO-REQUIREMENTS.md#首批-kubernetes-生产评审建议)。组件版本、产品和资源预算仍须在目标环境确认。

| 决策               | 建议配置与依据                                                                                                                                                                                                                                                                                                                 | 待验证                                                                                                                                     |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------ |
| 平台集群           | 3 个工作节点起步，每节点 4 vCPU / 8 GiB，3 个 Bento 副本分布在不同节点。平台侧高可用入口与状态库存储分别核算，状态库资源不占这组 Bento 定容预算。3 节点用于在单节点失效后保留两个服务副本。                                                                                                                                    | 剩余副本能否承载 60 条长连接、双向各 4 条传输及控制面请求，测量入口缓冲、内存和连接数。                                                    |
| 沙盒集群           | 4 个沙盒工作节点起步，每节点 16 vCPU / 64 GiB。单环境初始资源请求按 2 vCPU / 4 GiB，按每节点至少 7 个可调度环境核对 CPU、内存、卷挂载与临时存储。失去一个节点后剩 21 个规划席位，覆盖 20 个环境。已有环境与启动中环境共同占用席位。                                                                                            | 控制器与系统开销后仍有 7 席，固定版本 DSH 的资源分布、启动速率和冷启动尾延迟。若 2 vCPU / 4 GiB 不成立，调整节点规格或数量再核对故障容量。 |
| 状态库             | 建议独立高可用 PostgreSQL，一个写主、两个跨节点副本。采用同步持久化确认，并只允许完成提交位置核对且旧主已隔离的副本接管。无法满足持久确认时返回可重试结果。此方案将幂等记录、权限、操作和租约纳入同一事务边界。                                                                                                                | 数据库选型、复制与切换规则、失主前后提交边界、故障后数据完整性及 1 秒受理与查询目标。                                                      |
| 跨集群连接         | 同一区域内使用私网。管理侧访问沙盒集群私有 Kubernetes API，应用侧经独立私有入口访问已绑定的 DSH Web。平台入口使用 TLS，域名按门户和环境子域名分隔。采用组织现有 OIDC，准入前确认服务实例故障承诺。撤权使用事件通知并建议最长每 10 秒复核一次，给 30 秒关闭时限留出传播余量。                                                   | 私网具体接法、故障域是否实际独立、端到端 TLS、连接中断与认证行为，通知丢失后的最坏关闭时间。                                               |
| PVC 与文件存储     | 选择可跨存储节点复制、可核实旧写入端隔离和后端删除的 CSI 存储。建议选独立于沙盒的 PVC、支持先绑定的 StorageClass，底层卷保留至授权处置。用单写访问能力和环境写入权记录共同约束重挂。持久化确认以文件按约定落盘后的成功回执为准。100 名成员的 1,000 GiB 文件额度之外另计 DSH 数据、暂存、副本和备份。                           | CSI 和 StorageClass 实际选择、复制确认语义、卷身份和写端隔离信号、文件回执的持久化时点、底层容量回收。                                     |
| 备份与恢复记录     | 将状态和卷的配对恢复点保留在独立于在线存储故障域的备份位置。保留可验证的恢复清单，关联平台恢复点、Workspace 与卷身份。已提交的撤权和销毁事件经可靠交接保存在可独立读取的审计记录中。恢复时须能验证覆盖到恢复开放前，发现交接缺口则保持受影响 Workspace 锁定。                                                                  | 备份介质、访问权限、跨恢复点的一致性与事件覆盖证明。在核准的数据规模下验证恢复时限。                                                       |
| DSH 与文件能力     | DSH 负责文件操作和冲突语义，Gateway 负责授权与传输，存储层执行 Workspace 总容量。                                                                                                                                                                                                                                              | 固定版本、原生边界、代理行为与卷计量。                                                                                                     |
| 版本变更与日常运营 | 逐副本滚动升级并先停接新连接、再排空已有连接。相邻版本需能读取同一操作和绑定记录。先引入兼容字段，待不再运行旧副本后再清理旧结构。升级失败优先回退已验证的应用版本，数据已经跨越兼容边界时按经演练的恢复或前滚路径处置。生产双人销毁按提案记录两名独立授权人，同一人不能同时完成范围确认与执行；执行时仍须复核确认及实际绑定。 | 有活跃连接和未决操作时的升级、回退和接手，值班告警与工单、审计和用户结果的关联。                                                           |

### E2B 沙盒部署

```mermaid
flowchart LR
    User["浏览器"] --> Ingress["Bento 高可用入口"]
    Ingress --> Bento["Bento 平台集群"]
    Bento --> DB["平台状态数据库"]
    Bento -->|"分配、查询、释放"| API["E2B 管理 API"]
    Bento -->|"通过后端服务入口代理"| Endpoint["E2B 沙盒应用入口"]
    subgraph Runtime["E2B 托管运行环境"]
        DSH["DSH 模板与沙盒实例"]
    end
    API --> DSH
    Endpoint --> DSH
```

E2B adapter 管理模板版本、实例引用和应用入口。Bento 保存 Workspace 绑定并统一授权。先验证释放计算后可恢复原 Workspace 和 DSH 持久数据，再确定持久化接法。验收覆盖托管入口故障、创建结果对账，以及通过新实例读回已保存文件。部署范围以供应方能力和实测恢复语义为准。

### OpenShell 沙盒部署

```mermaid
flowchart LR
    User["浏览器"] --> Ingress["Bento 高可用入口"]
    Ingress --> Bento["Bento 平台集群"]
    Bento --> DB["平台状态数据库"]
    Bento -->|"沙盒管理与状态查询"| Gateway
    Bento -->|"私有 TCP 转发"| Gateway
    subgraph Runtime["OpenShell 部署"]
        Gateway["OpenShell Gateway 服务"]
        State["Gateway 状态存储"]
        DSH["按模板与策略运行的 DSH 沙盒"]
        Gateway --> State
        Gateway --> DSH
    end
```

OpenShell adapter 使用平台侧服务身份访问 OpenShell Gateway，浏览器经 Bento Gateway 访问 DSH Web。Bento 保存 Gateway 标识和沙盒引用。Workspace 的存储接法由选定的 OpenShell 版本与运行环境决定，验收验证释放计算后原文件与 DSH 持久数据均可恢复。生产启用前验证 OpenShell Gateway 与其状态存储的故障切换，确认健康的 Bento 副本能重新建立指向原沙盒的转发。

## 软件架构图

```mermaid
flowchart LR
    subgraph Bento["部署模块：Bento 服务，同一 Go 可执行文件"]
        Portal["门户与环境 API"]
        Auth["OIDC 会话与授权"]
        Proxy["Go Gateway 反向代理"]
        Control["环境与 Workspace 控制面"]
        Reconcile["生命周期对账"]
        Repo["状态仓储接口"]
        Contract["Provider 与生命周期接口"]
        K8s["Kubernetes adapter"]
        E2B["E2B adapter"]
        OS["OpenShell adapter"]
        Portal --> Auth
        Portal --> Control
        Proxy --> Auth
        Proxy --> Control
        Control --> Repo
        Auth --> Repo
        Reconcile --> Repo
        Reconcile -->|"Ensure / Inspect / Stop / Reopen"| Contract
        Contract -.-> K8s
        Contract -.-> E2B
        Contract -.-> OS
    end
    Repo --> DB["部署模块：平台状态数据库"]
    K8s --> KR["部署模块：Kubernetes 沙盒"]
    E2B --> ER["部署模块：E2B 沙盒"]
    OS --> OR["部署模块：OpenShell 沙盒"]
    subgraph Image["部署模块：DSH 沙盒镜像"]
        Launch["启动入口确认 Workspace 可用"]
        Web["原生 DSH Web"]
        Launch --> Web
        Web --> WS["/workspace"]
    end
```

三个后端按各自能力运行 DSH 沙盒镜像或同等的模板。数据库保存平台记录和 Workspace 绑定。DSH 通过 `/workspace` 读写工作文件。

| 组件             | 职责                                                                                                                               |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| 门户             | 登录、展示用户可访问的环境与实际状态、发起生命周期操作、打开 DSH Web                                                               |
| Go Gateway       | 维护登录会话，根据环境 ID 和服务名授权并转发 HTTP、SSE 和 WebSocket                                                                |
| 环境控制面       | 生成环境 ID，校验归属，持久化分配绑定和操作结果，核对后端实际状态                                                                  |
| Provider adapter | 将平台操作映射到后端实例与服务，并报告实际状态、能力和存储语义                                                                     |
| Workspace 存储   | Kubernetes 环境通过 PVC 将独立于沙盒生命周期的 Workspace 挂载到 `/workspace`。重建沙盒前核对卷绑定和写入权，再挂载同一份文件系统。 |
| 沙盒内应用       | 由镜像入口启动 DSH Web、暴露就绪探测、维护应用自身的数据和执行状态                                                                 |

首版建议 Gateway、门户 API 和环境控制面共享一个 Go 可执行文件，按职责划分 Go 包。生产环境将该可执行文件部署为跨节点的多个副本。控制面及 Gateway 依赖 Go 接口，adapter 在启动入口装配。每个环境在创建时绑定 Provider 与模板版本，后续操作使用持久化绑定。

## 工程边界与目录

平台服务的内部实现与调用分别见 [Bento Server 设计](BENTO-SERVER-DESIGN.md) 和 [Bento Server 接口](../20-interfaces/BENTO-SERVER-INTERFACE.md)。

采用多工程目录，按可独立构建、测试或发布的交付物划分。MVP 的平台侧仍交付一个 Go 服务，门户、Gateway、环境控制面和 Kubernetes adapter 是该服务内的包。沙盒侧复用上游 DSH Web，在需要时交付运行模板或镜像。后续工程按实际交付需求加入。

| 职责             | 目录                          | 语言与交付                                                                                                                       |
| ---------------- | ----------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| Bento 平台服务   | `apps/bento-server/`          | Go。一个服务入口，包含门户、OIDC、Gateway、Workspace、生命周期对账和 Provider adapter。三个 adapter 先作为同一 Go 工程的内部包。 |
| DSH 沙盒镜像打包 | `deploy/images/dsh/`          | 固定上游 DSH 版本，只打包启动脚本与原生工作目录配置。从仓库根目录用 `docker build deploy/images/dsh` 构建。                      |
| DSH Web 扩展     | `packages/dsh-web-extension/` | TypeScript。仅用于默认 Workspace 等集成，不接管 DSH 原生上传下载。通过 DSH 插件入口发布。                                        |
| 集群部署         | `deploy/kubernetes/`          | YAML 与必要的 Node.js 脚本，按平台、Provider 和验收环境组织。                                                                    |

Bento Server 的唯一 Go 入口位于 `apps/bento-server/main.go`，Go 模块声明与启动入口一起维护在该工程目录。可从仓库根目录运行 `npm run dev`，或在工程目录运行 `go run .`。仓库级检查和开发脚本放在 `scripts/`。新增 Go 工程时按各自的依赖与发布边界声明模块。

新增独立 Web 门户或服务时，放在 `apps/<职责>/`，由工程目录持有自己的构建入口和依赖。出现真实跨工程复用后，再把共享代码放到 `packages/`。项目以语言工具链和部署契约各自管理版本。统一的仓库检查入口运行相应工程的检查。

## 集群部署与故障切换

生产部署必须在承诺范围内的单实例或单节点故障后，于核准时限内恢复新请求入口和受影响 Workspace，并接手未完成的生命周期操作。故障期间允许短时中断，禁止绕过授权、数据绑定或写入权检查。入口和平台服务跨节点部署，具体故障域由目标部署配置明确。

| 部署部分          | 约束                                                                                                                                                                                                                                       |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 入口与 Bento 副本 | 高可用负载均衡将请求分发到不同节点的就绪副本。所有副本可独立处理登录回调、授权、环境 API 和代理请求。滚动升级先停止向退出副本分配新连接，再排空现有连接。                                                                                  |
| 会话与存储        | 登录会话、一次性凭据的消费状态、环境绑定、授权及操作记录能在任意副本读取。持久化存储支持自动故障切换。写入确认必须满足持久化要求。数据库故障期间，生命周期变更返回可重试结果，授权无法确认的请求拒绝访问。                                 |
| 生命周期协调      | 通过共享存储以事务约束同一 Workspace 的冲突操作，并用有期限的执行权和版本校验保护结果写入。副本退出后由其他副本接手，先核对 Provider 的实际状态。执行权过期时，后端请求仍可能完成，接手方继续用原分配键对账。                              |
| 长连接与隧道      | SSE 和 WebSocket 可以在故障时断开。客户端重连后由健康副本重新授权并连接原环境和服务。OpenShell 转发可由健康副本按绑定重建。撤权、停止或释放必须通知所有代理副本关闭相关连接，并通过有界的授权复核处理通知丢失。                            |
| 上游服务与应用    | 依赖的 OIDC、DNS、入口、存储和 Provider 管理入口均需要验证故障切换。OpenShell Gateway 及其依赖存储纳入验收。每个生产环境还需验证沙盒节点故障后能按照已声明的存储与恢复语义重新开放 DSH Web。无法满足故障切换要求的部署组合仅用于开发验证。 |

## 身份与 Web 路由

1. 门户通过 OIDC Authorization Code Flow 和 PKCE 登录。服务端验证 issuer、audience、签名、有效期、state 和 nonce，用 issuer 与 subject 标识用户。用户与环境的归属由平台持久化。
2. 门户使用平台域名及路径，例如 `/environments/{id}`。原生 DSH Web 优先使用独立环境子域名，例如 `<environment-id>.apps.example.com`，以保留应用的根路径、静态资源和长连接语义。子域名方案需要验证 DNS、TLS 和浏览器登录衔接。只有 DSH 的资源路径、跳转、Cookie 和长连接都能正确使用路径前缀时，才考虑以路径交付 DSH Web。
3. Gateway 从受信路由解析环境 ID，校验用户对该环境的访问权限，从控制面读取绑定，再通过 adapter 连接模板中允许的服务。环境 ID 和服务名只用于平台查询，目标主机和端口由 adapter 根据已验证绑定解析。
4. 门户与环境之间的凭据兑换、DSH 启动认证及 Cookie 边界见 [Server 门户与环境入口](../20-interfaces/BENTO-SERVER-INTERFACE.md#门户与环境入口)。

## Provider 契约

Provider 将平台的环境操作和应用连接映射到各后端。[Bento Server 接口](../20-interfaces/BENTO-SERVER-INTERFACE.md#provider-调用边界)维护进程内 Go 调用契约。

生产后端必须支持释放计算后重开同一 Workspace，并保留原文件与 DSH 持久数据。停止可按后端能力实现为保留数据并释放计算。挂起和原进程恢复属于可选能力，由 adapter 声明并经验证后展示。环境释放与 Workspace 销毁分别授权。

[Kubernetes adapter](../../apps/bento-server/internal/environment/kubernetes.go) 按稳定分配键创建 Agent Sandbox 和独立 Workspace PVC。Gateway 在复核 Sandbox、Pod 和原 PVC/PV 绑定及就绪状态后，经私网连接对应的 Pod IP 和 DSH 端口。重开复核并挂载原卷，核对旧写入权后才发布新绑定。

### 本地 E2B Embed 与 OpenShell 的共同接入

[Go Provider 桥接](../../apps/bento-server/internal/environment/local_bridge.go) 声明支持释放。门户按能力展示操作，服务端在调用后端前拒绝停止请求。启动与浏览器验收入口见 [本地 Provider 部署](../../deploy/local-providers/DEPLOYMENT.md)。

### E2B Embed adapter

[本地 E2B Embed adapter](../../scripts/providers/e2b-embed.mjs) 使用模板、实例引用和回环服务代理。释放计算前将停止写入后的 Workspace 与 DSH 数据归档到独立存储，重开时校验归档并恢复到新沙盒。

### OpenShell adapter

- `Ensure` 和 `Inspect` 通过 OpenShell Gateway 管理沙盒。模板固定 DSH 镜像、启动命令、服务端口与 OpenShell 策略。持久化 Gateway 标识和沙盒引用，用平台分配键生成稳定的沙盒名称。创建结果不明时先按原绑定查询并核对归属，归属无法确认时保留待确认状态。
- `DialService` 使用 OpenShell 的私有 TCP 转发连接模板声明的 DSH Web 端口。浏览器统一经过 Bento Gateway。adapter 管理转发、关闭和重连。隧道断开时重新连接已绑定沙盒，应用就绪状态通过实际探测确认。 [OpenShell 沙盒与端口转发](https://docs.nvidia.com/openshell/latest/sandboxes/manage-sandboxes.html)
- 本地 Docker 配置的 `Release` 先关闭路由和转发，再由 OpenShell 停止原计算并保留原 Workspace。重开复用 Gateway 沙盒登记，运行实例和代次必须变化。正式生产准入仍需独立验证删除沙盒后的原数据挂载。
- [本地 OpenShell adapter](../../scripts/providers/openshell.mjs) 使用配置的 Gateway 和 CLI。共享 Gateway 的生产组合仍须验证服务身份和实例归属，确保请求只能影响绑定的沙盒。

## 状态与失败恢复

实现约束见 [Server 状态与事务](BENTO-SERVER-DESIGN.md#server-状态与事务)和 [Kubernetes PVC 绑定](BENTO-SERVER-DESIGN.md#kubernetes-pvc-绑定)。

环境记录持久化环境 ID、拥有者、Provider、模板版本、分配键、实例引用及最后观测状态。Workspace 记录独立保存拥有者、后端存储绑定、写入权状态和销毁状态。生命周期操作单独记录操作 ID、幂等键、目标状态和结果。同一 Workspace 的冲突生命周期操作串行处理，包含计算释放、重开与数据销毁。

- 创建先持久化分配键，再调用 Provider。请求超时或平台重启后，使用原分配键对账。只有确认原请求未创建实例，或 Provider 能保证按同一键安全重试时，才重新发起分配。
- 环境状态以观察结果推进。实例存在且目标服务就绪后进入可用状态。收到停止或释放请求后先收回路由，再观察后端是否真正完成。
- Provider 不可达、超时或返回歧义时，将操作置为待确认并保留绑定。恢复后对账原实例。平台重启时继续未决操作，避免重复分配和遗留资源。
- Gateway 根据环境授权和可用状态提供连接。DSH 的就绪探测说明服务可以接收请求。任务是否完成、Session 是否可继续，依赖 DSH 提供的实际状态。

## Workspace 销毁

对应 [BEN-10](../10-requirements/BENTO-REQUIREMENTS.md#ben-10-workspace-销毁)。使用现有控制面、状态存储和操作记录执行。计算释放与数据销毁使用独立操作。

1. 授权运营人员确认目标 Workspace、所属用户、数据范围及备份保留规则。控制面核对原绑定，在同一事务内登记销毁操作并锁定 Workspace。授权或绑定校验失败时拒绝受理，保留原状态。
2. Gateway 拒绝新访问并关闭已有连接。控制面停止或释放计算，核对旧实例已失去写入权。等待期间拒绝重开、发起取回及交付在途取回文件。实际删除前确认在途只读取回任务已清理。无法确认写入权时保持锁定并继续对账。
3. 按锁定时记录的存储绑定，处置 Workspace 文件及所属 DSH 会话历史、附件和配置。存储身份变化时停止并重新确认。超时或部分完成时继续核对原操作与原对象。
4. 所有目标在线数据确认删除后记录在线销毁完成。在线容量按实际回收情况更新。备份保留和到期单独记录。留存脱敏销毁记录供恢复时核对，重新准入不会解锁原 Workspace。

MVP 在 Kubernetes 双集群上用运营入口跑通正常销毁，确认旧写入权已回收后删除。生产前另验收活动写入冲突、删除回执丢失、备份保留、恢复防护和各后端的实际删除结果。

## 备份与恢复开放条件

对应 [BEN-11](../10-requirements/BENTO-REQUIREMENTS.md#ben-11-生产运行与恢复)。备份覆盖平台状态与 Workspace 持久数据，包含 DSH 自行加载所需的持久数据。备份记录其恢复点和对应存储绑定。

1. 在隔离环境恢复平台状态和数据，核对 Workspace 归属、存储绑定及恢复点。恢复出的路由保持关闭。
2. 从独立于待还原快照的可信记录核对备份之后的撤权和销毁。恢复出的旧登录会话不能直接使用。应用最新授权与销毁锁定，核对仍在运行的沙盒、未决操作和旧写入权。
3. 仅开放归属、授权、销毁状态和写入权均已确认的 Workspace。可信记录缺失、覆盖区间无法确认或绑定不一致时，受影响 Workspace 继续锁定，由运营人员处置。
4. 生产演练先备份，再撤权或销毁，然后还原旧备份，验证旧权限和已销毁数据未重新开放。另验证可信记录不可用时保持锁定，以及原文件、数据绑定与恢复结果可追溯。

MVP 通过正常停止和重开验证原数据重新挂载，并保留操作、绑定、授权与销毁记录。生产在目标环境验证备份还原与故障切换。单节点故障和备份还原按需求的不同 RTO/RPO 基线分别验收。单故障的数据确认边界是平台事务的持久化回执和文件保存入口的落盘成功回执。

## 关键业务时序图

图中的 HTTP 状态用于说明候选契约。生命周期操作持久化后返回 `202 Accepted`，客户端凭操作 ID 查询。查询成功使用 `200` 并携带业务状态。认证或授权失败分别返回 `401` 或 `403`，状态暂时无法读取或写入时返回可重试错误。Provider 超时保留原操作，查询继续返回待确认。

### 登录、首次分配和访问

```mermaid
sequenceDiagram
    actor U as 用户浏览器
    participant G as Bento Gateway / 门户
    participant I as OIDC
    participant C as 环境控制面
    participant S as 平台状态存储
    participant K as Kubernetes API
    participant P as Provider adapter
    participant D as DSH Web
    U->>G: 发起登录
    G-->>U: 重定向到 OIDC
    U->>I: 完成认证
    I-->>U: 携授权码重定向
    U->>G: 提交登录回调
    G->>I: 兑换授权码
    I-->>G: 返回令牌
    G->>S: 保存已验证身份的登录会话
    S-->>G: 会话写入成功
    G-->>U: 设置会话并重定向到门户
    U->>G: 打开默认 Workspace
    G->>C: 校验归属并登记环境分配
    C->>S: 写入 Workspace ID、预期 PVC 绑定、操作 ID 和分配键
    S-->>C: 事务提交成功
    C-->>G: 返回已受理与操作 ID
    G-->>U: 202 Accepted，返回操作查询入口
    C->>K: 创建或核对预期 PVC 并确认绑定
    K-->>C: 返回绑定状态与实际卷身份
    Note over C: 核对 PVC 归属、UID 和底层卷标识
    C->>S: 保存实际 PVC 绑定
    S-->>C: 事务提交成功
    C->>P: Ensure 原分配键与实际 PVC 绑定
    P-->>C: 返回调用结果，实例绑定待观测
    C->>P: Inspect 实例与应用就绪状态
    P-->>C: 返回绑定、挂载及应用状态
    C->>S: 提交已验证的实例绑定与完成状态
    S-->>C: 事务提交成功
    loop 直到操作完成或失败
        U->>G: 查询操作状态
        G->>S: 读取当前用户可访问的操作
        S-->>G: 返回状态与结果
        G-->>U: 200，返回操作状态
    end
    U->>G: 成功后重新读取 Workspace 摘要
    G-->>U: 返回 Workspace ID 和当前入口
    U->>G: 申请环境访问凭据
    G-->>U: 返回一次性环境入口
    U->>G: 在环境域名兑换凭据
    G->>D: 经绑定执行 DSH 启动认证
    D-->>G: 返回 DSH Web 会话
    G-->>U: 建立环境会话和 DSH 会话，跳转到根路径
    U->>G: 访问 DSH Web
    G->>S: 校验权限与环境绑定
    S-->>G: 返回已授权绑定
    G->>D: 经已核对的私网目标转发 HTTP 请求
    D-->>G: 返回 HTTP 响应或长连接握手
    G-->>U: 转发响应，握手成功后转发应用事件
```

### 上传文档、停止和重新打开

```mermaid
sequenceDiagram
    actor U as 用户浏览器
    participant B as Bento
    participant P as Provider adapter
    participant D as 沙盒内 DSH Web
    participant W as Workspace 持久卷
    U->>B: 从 DSH 会话添加附件
    B->>D: 授权后代理原生上传
    D-->>B: 返回会话附件回执
    B-->>U: 显示附件已接收
    Note over U,D: 以下步骤要求用户另行保存到指定路径
    U->>B: 请求保存到 Workspace
    B->>D: Gateway 授权并代理 DSH 请求
    D->>W: 写入 /workspace/资料/样本.txt
    W-->>D: 文件写入确认或错误
    D-->>B: 返回写入结果与文件路径
    B-->>U: 成功时返回路径，失败时返回错误
    U->>B: 停止环境
    B-->>U: 操作落库后返回 202 与操作 ID
    Note over B: 撤销路由并关闭已有连接
    B->>P: 请求停止计算并保留 Workspace
    P-->>B: 返回停止请求已受理
    B->>P: 查询停止状态及旧写入权
    P-->>B: 返回原实例与卷的观测证据
    Note over B: 确认旧写入权已回收后才完成停止或允许重开
    U->>B: 查询停止操作
    B-->>U: 200，返回已停止
    U->>B: 再次打开 Workspace
    B-->>U: 操作落库后返回 202 与操作 ID
    B->>P: 按原 Workspace 绑定恢复或新建沙盒
    P-->>B: 返回已受理与实例引用
    B->>P: 检查挂载和 DSH Web 就绪
    P-->>B: 确认原持久卷已挂载且服务就绪
    U->>B: 查询重开操作
    B-->>U: 200，返回重开操作已完成
    U->>B: 查询 Workspace 并调用 access 获取一次性入口
    Note over U,B: 兑换入口并完成 DSH 启动认证
    U->>B: 在新会话中打开原文件
    B->>D: 转发已授权的读取请求
    D->>W: 读取 /workspace/资料/样本.txt
    W-->>D: 返回原文件或读取错误
    D-->>B: 返回文件响应
    B-->>U: 转发读取结果
```

上图的路径写入和重开是独立验收目标。DSH 在挂载卷的 `.dsh/attachments` 中持久化附件，上传不会自动在卷根发布同名文件。下载从原生文件树读取已有文件。Bento 负责授权、绑定及重挂载，不改写原生传输协议或整读上限。

### 创建超时与副本接手

```mermaid
sequenceDiagram
    participant A as Bento 副本 A
    participant S as 平台状态存储
    participant P as Provider adapter
    participant B as Bento 副本 B
    actor U as 用户浏览器
    U->>A: 申请环境
    A->>S: 记录未决操作与分配键
    S-->>A: 返回已提交的操作 ID
    A-->>U: 202 Accepted，返回操作 ID
    A->>P: Ensure 原分配键
    Note over A,P: 响应期限内未收到结果，或副本退出
    B->>S: 取得执行权并读取原分配
    S-->>B: 返回操作版本和分配键
    B->>P: Inspect 原分配键
    alt 已找到并核对原实例
        P-->>B: 返回可验证的实例绑定
        B->>S: 提交原实例绑定与观测状态
        S-->>B: 事务提交成功
    else 后端确认可安全重试
        P-->>B: 返回可安全重试的依据
        B->>P: 使用同一分配键再次 Ensure
        P-->>B: 返回受理结果，继续检查就绪
        B->>S: 保存受理结果和当前状态
        S-->>B: 事务提交成功
    else 结果仍不明确
        P-->>B: 返回未知或后端不可达
        B->>S: 保存待确认状态
        S-->>B: 事务提交成功
    end
    U->>B: 查询原操作 ID
    B->>S: 读取最新操作状态
    S-->>B: 返回观测结果
    B-->>U: 200，待确认时附下次查询提示
```

## MVP 测试部署图 · Kubernetes 双集群

MVP 使用一套 Bento 平台 Kubernetes 集群和一套沙盒 Kubernetes 集群，采用 Kubernetes adapter。Bento 通过真实集群边界的管理 API 和私有 Web 路径访问沙盒。部署使用真实 OIDC、持久状态和 Workspace 卷。多副本与故障切换能力按生产门槛验收。E2B 和 OpenShell 单独验收。

```mermaid
flowchart LR
    Test["测试浏览器"] --> Ingress
    OIDC["测试 OIDC"] --- Bento
    subgraph A["集群 A：Bento 平台测试集群"]
        Ingress["测试域名与入口"]
        Bento["Bento 服务"]
        DB["测试状态数据库"]
        Ingress --> Bento
        Bento --> DB
    end
    subgraph B["集群 B：Kubernetes 沙盒测试集群"]
        API["Kubernetes API"]
        Ctrl["Sandbox 控制器"]
        Route["私有 DSH Web 入口"]
        Runtime["两个用户的独立 DSH 沙盒"]
        Storage["持久存储，每个 Workspace 一个 PVC"]
        API --> Ctrl
        Ctrl --> Runtime
        Route --> Runtime
        Runtime --- Storage
    end
    Bento -->|"受限服务身份访问生命周期 API"| API
    Bento -->|"私网连接 DSH Web"| Route
```

MVP 测试覆盖两用户的独立环境、真实浏览器登录和 DSH 交互，以及保存多种类型文件后正常停止、重开并读回原文件。平台副本接手、沙盒节点和存储节点失效后的挂载进入生产前故障演练。测试 OIDC 如果只有一个实例，本轮仅验证登录流程，生产验收仍须独立验证身份服务切换。

## 交付与后端准入

MVP 使用 Kubernetes 双集群，按 [MVP 验收](../10-requirements/BENTO-REQUIREMENTS.md#mvp-验收)完成 OIDC、双用户隔离、多类型文件导入与原路径复用、计算停止及释放后重开、正常退出、取回和销毁。MVP 保留可沿用的资源绑定和操作记录。故障注入、异常对账和恢复目标随生产前验收执行。

生产共用跨节点 Bento 副本、高可用入口和状态存储。按 [生产上线验收](../10-requirements/BENTO-REQUIREMENTS.md#生产上线验收)进一步验证依赖切换、备份恢复、容量隔离、升级和运营审计。各后端分别提交释放后重开、文件校验、DSH 持久数据重新挂载、撤权和故障切换证据。某个后端未满足共同门槛时，仅用于开发验证。

| 后端       | 部署与准入核对                                                                                                                   |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------- |
| Kubernetes | 验证释放沙盒后独立 PVC 保留，新沙盒挂载原卷。双集群管理和私有 Web 路径分别演练故障。验证沙盒节点、存储节点失效和旧写入端隔离。   |
| E2B        | 在选定部署配置中验证释放实例后可取得原 Workspace 和 DSH 持久数据，并由新实例加载。单独验证托管管理入口、应用连接和创建超时对账。 |
| OpenShell  | 验证删除沙盒后原数据可供新沙盒挂载。验证 OpenShell Gateway 及其状态存储的故障切换、私有转发重建和撤权后的连接关闭。              |

### 成员管理角色与变更

同一个 Bento 部署的副本使用共享 PostgreSQL 中的 `bento_member_roles` 判定角色，OIDC 会话只提供已验证的成员身份。未分配角色的成员按 `member` 处理。三种角色均可使用自己的 Workspace。

| 角色         | 已登记的额外职责                                                    |
| ------------ | ------------------------------------------------------------------- |
| `member`     | 无                                                                  |
| `operator`   | 成员登记、退出、恢复以及现有 Workspace 处置查询、文件取回和销毁入口 |
| `maintainer` | 在成员门户读取本部署的新 Workspace 分配状态                         |

分配暂停与恢复继续使用下节已有的数据库维护入口。拥有数据库维护授权的管理员用个人数据库登录身份执行角色变更，输入已登记的 Bento 成员 ID、目标角色和变更原因。函数默认撤销 PUBLIC 的调用权限，使用调用者自身的数据库权限。门户、OIDC 声明或 Bento 运营身份均无法授予角色。数据库变更和审计一并提交。

```sql
SELECT bento_set_member_role('member-id', 'operator', '工单号及授予原因');
SELECT bento_set_member_role('member-id', 'maintainer', '工单号及调整原因');
SELECT bento_set_member_role('member-id', 'member', '工单号及撤销原因');
```

函数返回 `changed`、`unchanged` 或 `unknown_member`。通过 `bento_member_role_audit` 核对登录数据库身份、成员 ID、原因、原角色、请求角色、结果和写入时间。既有成员与处置记录继续保存各自的业务目标及结果，文件内容和 OIDC 令牌无需进入角色审计。旧版配置中的 `BENTO_OPERATOR_MEMBER_IDS` 仅导入尚无角色行的已登记成员，显式分配 `member` 后，保留该行以防重启重新授予。

全部提供服务的副本完成升级后方可启用动态角色变更。提交后所有升级副本的新请求使用相同角色，当前 OIDC 会话继续用于允许的职责。授权写入在成员锁内重新检查权限。文件领取预留在角色行锁内校验，文件发送仍受成员锁保护。变更等待已取得相应锁的操作结束。取回后台在开始提取与提交文件前检查角色，已授权的持久处置按原流程对账。回退到仅使用静态配置的版本前，须先撤下其特权入口，避免重新启用已撤销权限。

### Kubernetes 新分配维护控制

当前 Server 通过既有 Kubernetes Provider 配置接入唯一部署后端，启动需要模板、镜像、存储类、容量和 Kubernetes 连接配置。成员门户使用该部署的默认 Workspace 入口。

共享 PostgreSQL 中的 `workspace_allocation_admission` 是新 Workspace 登记许可的唯一来源。数据库首次迁移沿用当前配置的 Kubernetes 正常分配许可。后续启动保留运维设置。真正插入新 Workspace 时，数据库触发器在事务内锁定许可行并校验，切换命令的提交与新登记有明确先后。旧副本沿用同一插入路径，已存在 Workspace 的冲突重投不触发门禁。迁移部署到共享状态库后即可切换，应用版本回退时保留数据库触发器和许可行。

由持有状态库维护权限的运维人员，在确认数据库属于目标 Bento 部署后执行以下命令。核对命令返回的唯一行及设置值，并确认事务已提交。暂停后，从成员门户验证未初始化状态及已有 Workspace 访问。恢复前先核对部署已有 Kubernetes 配置与准入记录。

```sql
-- 进入维护
UPDATE workspace_allocation_admission SET enabled = false
WHERE backend = 'kubernetes' RETURNING backend, enabled;

-- 恢复新分配
UPDATE workspace_allocation_admission SET enabled = true
WHERE backend = 'kubernetes' RETURNING backend, enabled;
```

进入维护前已登记的分配可按原操作和分配键继续对账。已开放环境沿用原访问授权，已保留数据沿用原取回授权和绑定。门户只显示当前默认入口和维护状态。组织的运维权限分工、生产准入证据及其他后端的接入由对应场景验收。

## 待确认事项

- Kubernetes 验证环境、Agent Sandbox 版本、最小 RBAC、入口和持久卷配置。
- 门户及环境域名、TLS 终止位置、OIDC 提供方和 DSH Web 登录衔接。
- 核准环境的 PostgreSQL 切换、备份与恢复方案，以及 DSH 持久数据联合验收。E2B 和 OpenShell 的持久化接法以准入实测为准。

设计讨论见 [DSH 与 Kubernetes Sandbox 对比会话](codex://threads/01a253ff-8658-7491-8152-77bbefed3711)。
