# BEN-12-02 原生终端改名、删除与保存竞争

2026-12-16，Worker B 在 server-007 L3 按[需求](../../10-requirements/BENTO-REQUIREMENTS.md)完成应用等效隔离验证。DSH 0.2.2-rc.5 的 workspaceFiles 提供 list、read、readBytes、search、stat 和 changes。本次使用原生 terminal/create、terminal/attach 和 /api/remote.mux，验证终端用户执行的文件操作。保存采用同目录暂存再替换。结果只适用于该原生入口和交错，未验证图形编辑器、生产 CSI、组织身份或规模。

## 环境与边界

基线 0caab47e6eed2a409c442627ac489d6222f04049。Go 1.25.3 linux/amd64 测试二进制 SHA-256 为 930fdec0ddcb1adfd313b03a8b97ff4446d1f67113fc15d28e341aa5667917dd。与 ef664e1 相比，Gateway、Go 模块清单与锁文件、deploy/images/dsh 无差异，其他变化涉及文档、本地提供方、OpenShell 和附件检查。实跑 bento-l3-dsh:ef664e1，ID 为 105289dddea825c12c9a1c64556373527be0e7987e92cf7bb083f7c78b48221f，Node 24.19.0。

沿用[中断验收](BEN-05-07-PDF-IMPORT-INTERRUPTION-VERIFICATION.md)的内存授权、固定绑定和真实 Gateway。常驻五容器停止。两名合成成员各用独立 DSH 和新建 64 MiB tmpfs，容器共享隔离网络，无宿主端口发布。两组均经票据、session/create 和 terminal/create 初始化。直连组的操作流从观测点 8780 到 Alice DSH 8790，代理组先过 Gateway 8766。Bob 经 8767、8781 到 8791。观测点记录两个方向的消息并原样转送。

## 结果

每轮恢复 source.txt 为 old，清除 target.txt 和 stage.txt。竞争时第二终端写完 stage.txt 后等待，第一终端完成 mv 或 rm 并取样后才放行第二终端将 stage.txt 移至 source.txt。两个终端分别输出命令退出码 0。以下为观察结果。卷总占用取 statfs，单位 KiB，顺序为初始、暂存（如有）、改删完成、最终。两组会话元数据不同，比较增量和各文件实际分配。

| 操作       | 改删后（不含暂存） | 最终                 | 直连        | 代理        |
| ---------- | ------------------ | -------------------- | ----------- | ----------- |
| 改名       | target 旧          | target 旧            | 56→56→56    | 80→80→80    |
| 改名与保存 | target 旧          | target 旧、source 新 | 56→60→60→60 | 80→84→84→84 |
| 删除       | 空                 | 空                   | 56→52→52    | 80→76→76    |
| 删除与保存 | 空                 | source 新            | 56→60→56→56 | 80→84→80→80 |

每个文件分配 4096 字节。旧内容 3 字节，SHA-256 为 cba06b5736faf67e54b07b561eae94395e774c517a7d910a54369e1263ccfbd4。新内容 updated 共 7 字节，SHA-256 为 27eb5e51506c911f6fc4bb345c0d9db6f60415fceab7c18e1e9b862637415777。所有阶段的路径、大小、分配及摘要逐项一致，最终均无暂存。

- 每组四次初始化、改名两次、删除两次、保存两次，各发一个 write，每次仅有一个对应上游输入。按 streamId、sequence 和消息摘要关联。Bob 写一次并在四次暂存窗口和八次终态共读回 12 次，member.txt 均匹配 neighbor。
- 五次成功升级、五次 open、33 次 write 和 33 次原生 ACK。发送与上游接收共 38 对，原生返回与客户端接收共 149 对，按完整消息 SHA-256 含重复次数核对一致。输出可拆帧，未发现原生输入重试或代理重放。文件系统内部调用次数不在代理计数内。
- 代理四轮开始时用 Bob 授权访问 Alice 的终端入口，均在升级前收到 401，无额外上游连接或输入，Alice 文件快照不变。拒绝发生在发送终端命令之前。

## 复跑

B 线私有目录 e2e/evidence/BEN-12-02/l3-0caab47/ 保存 check.go、o.json、run、probe.mjs 和 final.log。日志 SHA-256 为 afea7431da99728672d64e55af667e9cba8d02deeeda0ae1e12d613c0bc920b5。沿用本线归档布局，将 check.go 和 o.json 置于 /tmp/b507l3，其他 checkout 需同步替换 overlay 两端绝对路径。在 apps/bento-server 执行：

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -overlay=/tmp/b507l3/o.json -o /tmp/check ./internal/gateway
```

确认 L3 可用且宿主保留 8 GiB，将 check、run、probe.mjs 放入独立空目录。确认镜像 ID 后执行 `bash run >final.log 2>&1`。检查 PASS、五条 upgrade、四条 denied 401、逐流 ACK 和快照。输出分片数可变。run 在退出时移除两容器，本轮已回查无残留。
