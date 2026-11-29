# M5/M6 隔离节点验收计划

- **M6 公网来源诊断 + Android TUN/provision/revoke 端到端隔离验收（2026-11-29 18:43 +08；通过）**：在新栈 `xlb-lab-us-20261129-m6tlsdiag2` 用单台 `t3.small`、60 分钟 TTL、TCP 443 单一 `/32`、TCP 443 出站，复用现存 KMS P-256 key/实验 IAM。首个 AVD harness 在 Android SOCKS proof bridge stage 8 EOF；只读对比发现节点 SG 开放 `67.21.77.249/32`（代理出口），而 Android/raw host 直连来源是 `170.178.173.10`；第一轮包头未见公网 443 入站 SYN。仅将该 SG 唯一来源替换为 `170.178.173.10/32` 后，在同一栈重跑，`RemoteNodeAgentMemberTunInstrumentedTest` `OK (1 test)`（11.874s）。Android Keystore P-256 proof 与隔离 Agent provisioning `confirmed_test` 成功，公网 :443→HAProxy→Agent loopback :9444 可用，TUN 通过 checkip egress 返回 `44.244.36.120`；撤权回执 `confirmed_test`、upload/download final bytes 均非零，Android VPN network 退出且撤权后重连拒绝。Node `/v1/test/status` 最终 `active_sessions=0/capacity=3`。TCP 包只记录 SYN/FIN/RST flags，无 TLS payload；样本中 loopback FIN 先于公网 FIN/客户端 FIN。未以包顺序归因具体 revoke socket，也不代表生产会员。Node Agent 停止、tcpdump/AVD/SSM forward 关闭；CloudFormation stack absent、EC2 `terminated`、EBS/ENI/SG/Scheduler/SSM managed instance/session 均无残留；未改 KMS/IAM/业务服务器，最终账单未知。此为单 AVD + 合成 peer + `confirmed_test`，总首发 5/12 和 Android/M6 2/3 不变；双真机真实 member profile/生产 trust mapping 仍待验。

- **Android Keystore proof bridge→本机 Agent AVD regression（2026-11-29 17:34 +08；3/3 通过，不是 live-node 验收）**：专用 `xlb-m9-recovery` API 35 AVD（显式 serial `emulator-5554`）运行 `DeviceProofCertificateInstrumentedTest`：installation-scoped Keystore P-256 证书生成、native loopback SOCKS proof bridge 认证及到合成 Node Agent peer 的 round-trip 均通过；第二 independent installation key 不能复制第一身份访问 peer。JDK 21 下 `assembleDebugAndroidTest`、JVM tests、`lintDebug` 通过。未接触真机/AWS/member API/真实 profile；AVD 已关闭。该结果不替代下一次远端会员线路与撤权回执验收。

- **M5/M6 live harness 协议 Node ID 守卫修复（2026-11-29 17:22 +08；离线通过）**：`bridge/live_acceptance_test.go` 曾要求协议 `node_id` 带 `xlb-lab-` 前缀，该前缀属于 CloudFormation stack/resource label，不符合 Android/PHP/member-proof 的 UUID 协议身份。现在守卫改为 UUID；回归接受 UUID 并拒绝 stack slug。修改前测试已复现“合法 UUID 被拒”；定向回归与 `go test -race ./...`、`go vet ./...`、`go build ./...` 通过。未进行 live 请求或 receipt。下次 harness 参数须分别传 stack name 给 inventory、UUID 给 Agent/protocol，不能复用同一个字符串。

- **Node Agent production-shaped v2 + 已有 KMS key 隔离实启（2026-11-29 17:06 +08；TLS/mTLS health 通过，会员数据面未验）**：复用当前 `Enabled` P-256 `SIGN_VERIFY` key 与已有 `xlb-lab-access-usw2` 专用 IAM/profile；CloudFormation 新建仅一台 `t3.small`、60 分钟 TTL 的 `xlb-lab-us-20261129-prodnode1`，安全组无 ingress、仅 TCP 443 egress。公网 AMI 中从固定公开主线 commit `bb5d8d8fbdc999653a051822748b9058daa7f655` 构建 Agent。按隔离节点 UUID 生成本地短期 CA/admin client bundle 和匹配 KMS public certificate，`node-lab-certificates verify` 成功；production-shaped runtime v2 使用专属空 state directory，证书/runtime 权限分别 0644/0600、state dir 0700。systemd service active，管理/data listener 精确绑定 `127.0.0.1:9443/9444`。经 SSM port-forward，admin mTLS 完成 TLS 1.3 + ECDSA handshake，`GET /healthz` HTTP 200 `status=ok`、`GET /v1/test/status` 为 `active_sessions=0/capacity=3`；不带客户端证书会被 TLS `certificate required` 拒绝。全程无 member peer/session、Android TUN、公网节点 ingress、流量或 revoke receipt，故不证明会员连接/M6/断流，也不增加 Node Agent 或总上线门。结束后 Agent inactive、SSM session 停止、stack delete 后精确 inventory：CloudFormation absent、instance terminated、EBS volume/ENI/security group/Scheduler absent、SSM managed instance/session absent；本地临时 cert/KMS public key/runtime/SSM payload 已清理。未建改 IAM/KMS 或碰业务服务器；账单最终结算未知。

- **M6 fake-KMS HTTP/2 proof-bridge fixture teardown race（2026-11-29 14:15 +08；修复通过）**：GitHub CI run `46228645641` 暴露 fixture 在 `t.TempDir` 清理时 peer-store 仍被 Node Agent HTTP/2 `ConnState` 回调更新。测试现包装 Agent `ConnState`，在 `server.Close()` 和 server loop 退出后等待已接受连接均进入 `StateClosed/StateHijacked`，再允许测试临时目录 cleanup。Node Agent 定向 race test `-count=100` 为 100/100；全 `go test -race ./...` 234/6 packages、`go vet ./...`、`go build ./...` 通过。紧接修复前的独立主线 CI `dcccb58` run `46231925432` 为 8/8 jobs success（包含 MySQL/PostgreSQL、Android、Node Agent）；不再把旧 run 的 teardown race 作为可接受波动。

- **M6 Android→隔离 KMS 节点 tunnel/revoke（2026-11-29 13:58 +08；单 AVD 通过）**：按既有授权使用单台 `t3.small`/60 分钟 TTL 节点 `xlb-lab-us-20261129-m6packet1`，来源只允许当时终端 `170.178.173.10/32:443`，出站 TCP 443，复用已存在 KMS/IAM。KMS-backed Node Agent 与模板 HAProxy passthrough 实际运行；专用 Android API 35 AVD 成功完成 `confirmed_test` provisioning receipt、Android Keystore P-256 proof、profile 校验、系统 TUN egress（返回预期节点 IP `35.92.117.214`）、主撤权 receipt（upload/download final bytes 均非零），旧活动流关闭且 Android VPN Network bounded wait 内消失；`OK (1 test)`，7.879s。短时 tcpdump 仅筛 SYN/FIN/RST flags，不捕获 TLS payload；观测撤权时 `127.0.0.1:9444` Agent 先发送 FIN，随后公网 `:443` FIN 到 AVD，符合 Agent→HAProxy→客户端关闭顺序。第一次 instrumentation 参数省略显式 `:443`，被 profile endpoint 精确匹配断言拒绝；修正后第一次数据面运行成功但撤权后 10s 内未关 VPN。代码审计发现 remote-acceptance-only monitor interval 60s，已调为 1s（普通会员 10s 不变）；app JVM tests、lint、Debug/AndroidTest 构建和随后的远端复跑通过。Agent inactive、SSM sessions terminate、AVD 关闭、本机证书/temp files 删除；精确 CloudFormation delete waiter success，inventory：stack absent、EC2 `terminated`、EBS/ENI/SG/Scheduler 无残留；未改 KMS/IAM/业务服务器，未核账单。此为单 AVD、单一隔离 endpoint 的 `confirmed_test`，不是双设备 proof identity、生产节点或稳定性证明；M6/总放行 5/12（42%）不变。

- **M6 Android/Node TLS path source audit（2026-11-29 13:18 +08；离线完成）**：Android JNI proof bridge 通过 `proofbridge.Manager` 调用与 Node Agent 共用的 `bridge.Bridge`，共用 TLS 1.3、由 HTTPS hostname 导出的 SNI、服务端 CA roots、proof client certificate、`h2/http/1.1` ALPN 和 HTTP/2 transport；Node Agent server 同样要求 client certificate。代码对照未发现可安全修复的客户端参数差异。Android AVD 经 Keystore proof→本机 Agent→TUN 的 echo 和撤权生命周期 2/2 通过，而远端 Android stage 8 与 Agent TLS EOF 均指向 TLS/HTTP 建立前关闭。下一次隔离测试应在同一时段采集公网 `:443` 与 Agent loopback `127.0.0.1:9444` 的短时 TCP/TLS 包元数据及 Android stage，以判定 FIN/RST 首发方向；只保留脱敏结论，不提交 packet capture/流量内容，不调松信任或设备门。

- **M6 Android 本机 Node Agent/TUN/撤权回归（2026-11-29 13:11 +08；AVD 通过）**：专用 API 35 `xlb-m9-recovery` AVD 上执行 `:app:connectedDebugAndroidTest` 并仅筛选 `MemberTunnelTunInstrumentedTest`，2/2 通过：本机 Agent fixture 的授权 peer 经系统 TUN 完成 TCP echo；撤权发生在启动探测中时 VPN 不发布 connected、不保留路由或 peer session，停止后 probe 计数不再增长。根任务曾把类筛选参数传给 `process-death-host` 并导致该无关模块初始化失败，改为 app module 定向任务后成功。AVD 随即关闭。该结果覆盖 Android Keystore + 本机 proof + TUN 生命周期，不是隔离 AWS 节点、真实会员会话、真实 egress 或 M6 远端撤权回执。

- **M6 真实 KMS signer + Node Agent TLS 1.3/HTTP/2/mTLS 本机验收（2026-11-29 12:59 +08；通过）**：opt-in live test 使用已授权 AWS KMS P-256 key，经 Node Agent `NewDataPlaneServerWithNodeTLSIdentity` 提供 TLS 1.3/HTTP/2 数据面；要求客户端证书，`/healthz` 返回 HTTP/2 200。实际 KMS `GetPublicKey`/`Sign` 请求完成，2.37 秒通过；全 Node Agent race suite 234 项/6 packages、vet/build 通过。只读核验 `xlb-ops` 有效、key 当前 Enabled、匹配隔离 CloudFormation 栈均 DELETE_COMPLETE；本轮未修改任何云资源。结合前一条 fake-KMS proof bridge SOCKS→echo fixture，可将后续调查聚焦 Android TLS 客户端与公网 HAProxy/节点证书链；本验收没有 Android Keystore、设备 proof、外部 ingress 或真实会员流量，不解释此前 stage 8 EOF，也不构成 M6 放行。

- **M6 proof bridge + KMS-style node TLS identity 本地集成 fixture（2026-11-29 12:44 +08；离线通过）**：新增 Node Agent bridge test，使用 fake in-memory KMS API → `KMSNodeTLSIdentitySource` → P-256 `crypto.Signer` server cert，启动 `NewDataPlaneServerWithNodeTLSIdentity` TLS 1.3/HTTP2 服务端（`RequireAnyClientCert`），经 proof bridge SOCKS 连接和 echo round-trip 成功。全 Node Agent race suite 234 项通过。此 fixture 使用进程内 ECDSA fake 签名，不是 AWS KMS live、Android Keystore client 或公网 HAProxy ingress；它缩小为通用 KMS signer + HTTP2 + bridge stack 在本机可工作，但不排除 live EOF 的 AWS key/叶证书/网络路径差异。M6 未通过，下一步对照隔离包与 live KMS 签名/HAProxy 路径，未有回执前不新建云窗口。

- **M6 同窗口最终 stage 8 回执与完整回收（2026-11-29 12:14 +08；未通过）**：在 `xlb-lab-us-20261129-m6diag1` 原单台 `t3.small` / 60 分钟 / 单一 `/32:443` 窗口内，更新 Node Agent 的 stage 4–8 诊断后二次复测。Android AVD 取得 provisioning receipt、Keystore proof、profile 后，proof bridge CONNECT 仍 SOCKS `5`；Android Debug 日志 stage 8 为 `Node closed the connection before completing TLS or HTTP setup`，同时间 Node Agent journal 有 loopback TLS handshake EOF。没有 stage 4 signer failure、stage 5 cert verify failure、stage 6 TLS alert、stage 7 TCP dial 或 stage 3 Agent HTTP rejection。管理 `/healthz` 在本窗口此前 `status=ok`；此次没有 Android TUN egress、节点出口 IP、主撤权 receipt、final byte 或撤权后拒连证据。不能据此确定 EOF 是客户端还是服务端先触发，也不能宣称 M6、断流或稳定通过。TTL Scheduler 先终止实例；随后精确 Node Lab delete plan→apply 与 CloudFormation waiter 成功。最终 inventory：stack not found、实例 terminated、卷/ENI/安全组空、Scheduler not found；未碰 IAM/KMS/业务服务器；最终账单未核。AVD/SSM 转发关闭。下一步先离线比较 KMS server TLS identity provider、Node Agent TLS 1.3 server handshake 与 Android Go `crypto/tls` signer/trust，构建匹配真实 SAN/EKU/CA 的本机 Android fixture；fixture 未定位前不要再建窗口。

- **M6 远端早关连接分类（2026-11-29 11:50 +08；离线通过，等待本窗口最后复测）**：stage 2 回执结合 Agent TLS handshake EOF 仍不能说明是 TCP dial、证书验证、TLS alert 还是 EOF。Node Agent 现在将 EOF/UnexpectedEOF 归为 stage 8，另分 TCP dial、peer certificate verification 和 TLS alert；回归检查只断言 stage 枚举、不暴露错误字符串。Node Agent race tests 233 项、Android Debug/AndroidTest/JVM/lint 通过。新分类尚未运行在云端；同一 `m6diag1` 节点 TTL 至 `04:05:28Z`。最后一次测试只更新 Agent binary 后重跑 harness，取得 stage 后立即回收，不再延长或重建窗口。

- **M6 stage 分类首轮远端回执及 signer 子分类（2026-11-29 11:31 +08；未通过）**：按已授权范围复用既有 IAM/KMS，创建单台 `t3.small`、60 分钟、TCP 443 单一 `/32` 入站窗口 `xlb-lab-us-20261129-m6diag1`；协议 Node ID 为独立 UUID、peer-store 使用空独立路径，未新增 IAM/KMS。Linux Agent 包传输 hash 匹配，证书 bundle verifier 通过，Node Agent 使用 P-256 KMS signer 启动，mTLS health 返回 `status=ok`。Android disposable AVD 再次到达本地 proof bridge 后，在远端 CONNECT 得 SOCKS `5`；脱敏诊断 logcat 报 stage 2 `Node TLS or transport connection failed`，节点 journal 有 loopback TLS handshake EOF，节点 `active_sessions=0/capacity=3`。没有 TUN egress、节点出口 IP 回执、撤权主回执或 final bytes。基于 stage 2 尚不能区分客户端 `crypto.Signer.Sign` callback 与对端 TLS/transport，离线新增 stage 4 `Android Keystore signer failed during TLS`；该代码刚完成 build/Go 回归，本窗口尚未用 stage 4 版本复跑。下一步用这同一窗口重新构建并跑单次 harness 查看是否出现 stage 4；否则把范围缩到节点 TLS handshake/网络入口，之后停 Agent 并回收栈。不得将 mTLS health、SSM、或 TLS EOF 当作 Android 隧道、断流或稳定性通过。

- **M6 proof bridge 脱敏故障分类（2026-11-29 10:57 +08；离线通过、等待 live 复测）**：proof bridge 现在将 Android socket protect 失败、Agent TLS/transport 失败和 Agent 拒绝分成三种 coarse stage。只在 Android Debug `XlbProofBridge` logcat 输出类别，不写凭证、endpoint 或原始错误。测试覆盖拒绝保护、远端不可达以及成功连接不报警；Node Agent race tests 227 项、proofbridge Go tests 8 项、Android Debug/AndroidTest/JVM/lint 构建通过。此次没有活动云节点，未观察到任何新的 stage；这只是下一轮诊断准备，不算 M6 egress/revoke/final-byte 验收。下一步在一台隔离 TTL 窗口做一次 AVD harness，按 stage 选择对应修复，不重复盲试。

- **M6 proof bridge→Node Agent CONNECT 故障复测与窗口回收（2026-11-29 10:31 +08；未通过）**：用户恢复登录后 `ops/aws-cli sts get-caller-identity --profile xlb-ops` 返回 root。精确栈 `xlb-lab-us-20261129-m6uuid2` 原为单台 `t3.small` running、SSM Online、TCP 443 单一 `/32` 入站；仅延长同一实例约 70 分钟后复测。Android disposable AVD 收到 `confirmed_test` provisioning receipt、Keystore proof/profile 校验成功，建立 TUN，VPN Network 可连接本机 proof bridge SOCKS greeting。节点短时 socket 样本观察到测试时有 HAProxy→loopback Agent 9444 连接；节点本机 hostname 与固定 IP HTTPS canary 均 HTTP 200。原 TUN HTTPS egress 失败为 TLS handshake EOF；添加 Node Agent bridge remote dial 的 `VpnService.protect(fd)` 注入后，本机 bridge 集成回归确认 protector 被调用、全 Node Agent race suite 226 项通过、Android Debug/AndroidTest/JVM/lint 构建通过，但下一次远端 harness 在 SOCKS CONNECT 阶段收到 reply `5`，Node Agent 有相邻的 TLS handshake EOF。没有 egress IP、主路径撤权 receipt、final byte counters 或撤权后拒连回执；finally cleanup 不是主撤权验收。已停止 Agent 并删除精确栈；CloudFormation waiter 成功，最终复核 stack 不存在、实例 terminated、EBS 不存在、安全组和关联 ENI 无资源、Scheduler 不存在。用户已授权的 KMS/IAM 与业务服务器未改；未核最终账单。结果不是 M6 通过、生产断流或节点稳定性证明。下一步离线定位 Android signer/mTLS/TLS 错误至具体层，避免盲目再建窗口；之后才按回执做一次目标明确的隔离复测。

- **2026-11-29 Node Lab 证书工具 identity fail-fast**：`node-lab-certificates` 的 generate/verify 现在只接受 UUID 协议 `node_id`，并在读取公钥/校验证书包前拒绝 CloudFormation `xlb-lab-...` label。Android member proof 与 PHP peer API 将 node ID 定义为 UUID；资源 label 只用于 inventory/回收。回归验证 slug 被拒绝，peer-store identity/capacity 变更被拒绝；全 Node Agent race tests、vet/build 通过。真实 M6 仍须在会话恢复后 inventory 现有节点，并为该 UUID 选择独立 peer-store 路径；没有 Android TUN/egress/revoke 新证据，不增加上线门。

- **M6 KMS-backed Android AVD→隔离节点真实 egress 联验未通过并完成资源回收（2026-11-28）**：在美国线路已覆盖终端、`xlb-ops` CloudFormation/KMS 请求正常后，按已批准范围创建单台 `t3.small`、60 分钟、TCP 443 单一 `/32` 入站窗口 `xlb-lab-us-20261128-m6android`。复用 Enabled 的 P-256 KMS key 与 `xlb-lab-access-usw2` 权限栈，角色策略模拟对该 key 的 `kms:GetPublicKey`/`kms:Sign` 均为 allowed；KMS-backed Node Agent 通过 mTLS health check。Android disposable AVD 与 JDK 21 下 Debug/AndroidTest/JVM/lint 构建通过；instrumentation 已取得匹配的 `confirmed_test` provisioning receipt、完成 Android Keystore proof、校验 profile，并实际建立 system TUN route。验收期间发现并在隔离 runtime 中对齐 profile 的 bridge SOCKS 端口（17890）与 bridge listener；同公网出口探测站点的 TLS 握手从 Android→节点数据面提前关闭，固定 IP HTTP 探测也未收到有效 HTTP 响应，因此没有验证 egress IP、撤权回执、最终流量计数或撤权后 tunnel 关闭。测试失败后的 peer cleanup 请求由 instrumentation finally 执行，但该项没有把 cleanup 当成主撤权验收证据。已停止 Node Agent，删除隔离 CloudFormation 栈；复核栈不存在、EC2 为 terminated、安全组与 Scheduler 均不存在；停止 disposable AVD、关闭 SSM 转发，并清理本轮证书与私钥临时目录。业务服务器、既有 KMS key 与专用 IAM 栈未改。该轮证明 AWS KMS signer/Agent 启动、control mTLS、会员 grant proof、profile 校验和系统 VPN route 可到达；真实 Android 经公网 Node Agent 的 egress 与撤权仍未通过，不构成真实会员线路、生产稳定性或断流证据。

- **KMS 启动错误脱敏诊断（2026-11-27，本机）**：Node Agent 现在将 AWS KMS 的服务端错误转为安全的 error code 或错误类型，并沿启动错误链保留；回归验证 `AccessDeniedException` 可见且原始错误消息不回显。`go test -race ./...` 207 项/5 packages、vet/build 通过。该诊断没有确认 11-27 实例的实际 IAM 原因，也未运行远端 KMS 请求。

- **Android disposable AVD 到获批隔离节点联验（2026-11-27，未通过）**：Android instrumentation 使用 UUID 身份和 32-byte 随机 peer credential；JDK 21 + Android SDK 下 Debug、AndroidTest APK、JVM tests 与测试源码编译通过；测试读取验收参数中的隔离实例预期公网出口 IPv4，并断言 VPN 出口 IP 与之相等，当前只通过编译、尚未远端执行。窗口栈 `xlb-lab-us-20261127-m6member2` 为一台 `t3.small`、单个 `/32` 的 TCP 443 ingress、60 分钟 Scheduler TTL，截止时间 2026-11-26 18:55:28 UTC；EC2 检查通过且 SSM Online。Node Agent 的 KMS TLS identity 加载失败，没有监听管理/数据面端口，因此本轮没有由该节点产生 `confirmed_test` provisioning receipt，也没有运行 TUN 流量或撤权断言；已停止失败重启的 test service。随后 `ops/aws-cli sts get-caller-identity --profile xlb-ops` 返回 `ExpiredToken`，没有继续执行 AWS 查询或变更。用户重新登录后先只读确认 `XlbLabSsmRole` 的单 key KMS 授权参数和栈/残留状态，再安排获批窗口内复测与回收。M6 真实 Android→隔离节点链路仍未通过，既有合成 peer harness 结果不替代该项，也不证明真实会员链路或生产撤权断流。

- **KMS-backed Node Agent acceptance（2026-11-26，us-west-2）**：按 `$1` 人工预算上限和单台 `t3.small`、30 分钟 TTL 建立 `xlb-lab-us-20261126-kms`。专用 `xlb-lab-access-usw2` 权限栈中，`XlbLabSsmRole` 只获准对本次 P-256 key ARN 调用 `kms:GetPublicKey`/`kms:Sign`；IAM simulator 对该 ARN 为 allowed，对其他 ARN 为 implicit deny。Agent 源码固定在 main commit `9c81379c3ce804cddf0082ca9a3315485a882fe7`，远端安装临时本地 CA 颁发的公有 TLS leaf，由 instance profile 取得 KMS 凭证，启动 `NODE_AGENT_TLS_IDENTITY_SOURCE=aws-kms` isolated-test runtime。通过 SSM 端口转发运行 `XLB_LIVE_NODE_ACCEPTANCE=1` M5/M6 harness，完整 `TestLiveNodeProtocolAcceptance` race test PASS（48.298 秒）：12 进程争 3 个槽恰好 3 个接受；两个独立 P-256 peer 对复制身份同时/错峰请求均在容量空闲时 403；独立第二 peer 可连接；撤权回执匹配 node/peer/request、最终双向流量非零、旧身份重连拒绝、活动会话归零。测试后 Node Agent 服务停止，节点栈 `DELETE_COMPLETE`、EC2 `terminated`，EBS/ENI/安全组/Scheduler/SSM 托管实例均确认不存在。为减少重复创建，专用 XlbLab IAM access stack 保留且无 EC2 绑定；现有 `xlb-node-manager-access-usw2` 和其他业务资源未改。临时 key 已 `PendingDeletion`，预计 2026-12-03 16:11 +08 完成，待删除期间持续计费。该证据只验证真实 AWS KMS signer 在隔离 Node Agent 上的协议与合成 peer，不代表生产节点、会员真机、真实 member profile、商业撤权断流或严格限真实用户设备通过。

- **撤权后累计用量单调性与隔离节点复验（2026-11-26，us-west-2）**：`bridge/live_acceptance_test.go` 在撤权前读取 peer usage，撤权后验证 node/peer/generation/status、上传/下载累计值不下降，并要求最终 usage 与撤权回执完全一致。随后按现有授权重建专用实验 IAM 栈及单台 `t3.small`、30 分钟 TTL 节点 `xlb-lab-us-20261126-m5mon`；安全组无入站且仅 TCP 443 出站，Agent 使用本地构建的 `d64acb7` 对应二进制和临时 mTLS 测试证书，经 SSM 端口转发运行更新后的 `TestLiveNodeProtocolAcceptance`，race test 通过（1 个 live test）。Node Agent 全量 `go test -race ./...` 154 passed/5 packages、vet/build 通过。测试后节点和 IAM 栈均删除并达到 `DELETE_COMPLETE`；EC2 `terminated`，卷/ENI/安全组/Scheduler/SSM/`XlbLab*` roles 与 instance profile 均无残留，本机和节点测试密钥已清理。该复验只证明隔离 Agent 与合成 peer 行为，不代表真实会员线路、生产环境或客户设备撤权断流；AWS 账单未最终结算。

- **隔离 M5/M6 live acceptance（2026-11-26，us-west-2）**：按既有授权在 `xlb-lab-access-usw2` 创建专用 `XlbLab*` 角色/Profile，再以 `ops/node_lab.py` plan→`--apply` 建立单台 `t3.small`、60 分钟 TTL 节点栈 `xlb-lab-us-20261126-m5m6`。安全组无入站、仅 TCP 443 出站；实例 IMDSv2 required；Scheduler 在 17:22:11 UTC 设置 terminate。节点从公开仓库固定 commit `ccb3f2e` 编译 Agent，在节点本机运行 `XLB_LIVE_NODE_ACCEPTANCE=1 go test -run '^TestLiveNodeProtocolAcceptance$' -count=1 -v ./bridge`，SSM Command `b1b9f5d4-cad6-41a7-a1f8-af5d1744292a` 返回 `Success`，live test PASS。测试实际断言 12 进程竞争容量 3 时恰好 3 接受/9 容量拒绝；容量空闲时伪造第一设备身份的第二私钥同时、错峰各返回 403；第二独立 peer 自有身份可连接；撤权 `confirmed_test` 回执匹配 node/peer/request 且上传下载字节均非零；撤权后的旧身份重连 403，活动会话归零。该结果不比较撤权前后流量水位的单调历史，不证明会员 API/购买退款/真实 Android 隧道/生产节点/生产断流或严格限真实客户设备。Go 主机回归 `go test -race ./...` 154 passed/5 packages、`go vet ./...` 与 `go build ./...` 全部通过。验收完成后精确删除 node stack 与本轮 IAM access stack；node stack `DELETE_COMPLETE`，EC2 `terminated`，EBS/ENI/安全组/Scheduler/SSM 和 `XlbLab*` roles/Profile 均复核无残留。预算上限 `$1` 是人工上限，不是云账单封顶；未做账单查询或最终结算声明。本轮只为 M5/M6 隔离协议提供复验，不解除生产放行门。

- **AWS 资源只读盘点（2026-11-25，us-west-2，获批隔离实验标签范围）**：`ops/aws-cli sts get-caller-identity --profile xlb-ops` 返回 root principal。`cloudformation list-stacks` 显示所有 `xlb-lab-*` 与 `xlb-auto-*` 历史栈为 `DELETE_COMPLETE`，仅既有 `xlb-node-manager-access-usw2` 为 `CREATE_COMPLETE`。按 `ManagedBy=xlb-node-lab` 筛选 EC2、EBS、ENI、安全组、公网地址均为空；`xlb-lab-*` Scheduler 为空；`XlbLab*` IAM role/instance profile 为空；带 `ManagedBy` 标签的 SSM 托管实例数为 0。全部经项目包装器只读查询，没有创建、删除、延长 TTL 或修改云资源。该结果仅覆盖所列 XLB 实验资源筛选范围，不是全账号账单盘点。由于 11-21 M5/M6 synthetic live harness 已通过且没有新的协议变更，本轮未生成或执行云端 plan；真实 member profile、节点 endpoint/身份、生产用途 mTLS 材料与匹配回执仍未提供。
- **较早 AWS 查询快照（2026-11-25）**：用户告知已重新 `aws login` 后，项目包装器的 STS 请求返回 root 身份，但紧接着的 CloudFormation、EC2、EBS、ENI、安全组、Scheduler 与 SSM 查询报 `session expired`。该较早错误在同日后续复核未重现；后续的有界盘点结果见本文件第一条。此较早查询期间没有创建、删除、延长 TTL 或改动任何云资源。

- **当前 AWS 会话与资源状态（2026-11-24，只读复核）**：项目 `ops/aws-cli sts get-caller-identity --profile xlb-ops` 返回 `arn:aws:iam::289069331089:root`，当前会话有效。us-west-2 活动 XLB CloudFormation 栈只有既有 `xlb-node-manager-access-usw2`；历史 `xlb-lab-*` 栈均为 `DELETE_COMPLETE`；按 `ManagedBy=xlb-node-lab` 查询的 EC2、EBS、ENI、安全组、公网地址、Scheduler 均无结果，SSM 托管实例查询为空。只读，无资源写入。11-21 合成 peer live harness 已通过，之后 peer-store/data-plane 没有协议变更，未为重复验收重建资源；真实 M6 member profile、节点 endpoint/身份及可注入 mTLS 材料仍未提供。没有匹配节点回执时不宣称会员数据面断流。

- **历史只读复核（截至 2026-11-23）**：当时 `ops/aws-cli sts get-caller-identity --profile xlb-ops` 返回获批账号身份。us-west-2 活动 XLB CloudFormation 栈只有既有 `xlb-node-manager-access-usw2`，状态 `CREATE_COMPLETE`；精确查询 `xlb-lab-us-20261121-m5m6` 和 `xlb-lab-access-usw2` 均为不存在。`ManagedBy=xlb-node-lab` 标签下无 EC2/EBS/ENI/安全组/EIP/Scheduler；SSM managed instances 为空；`XlbLab*` IAM role/instance profile 为空；历史安全组 `sg-0db2cef785cbeeba3` 不存在。当时只读，没有 apply、创建、删除、延长 TTL 或其他云写入。该快照不证明当前资源状态。

- **历史只读复核（2026-11-22，用户重新 `aws login` 后）**：经项目 `ops/aws-cli sts get-caller-identity --profile xlb-ops` 验证获批账号会话有效。`us-west-2` 仅有既有 `xlb-node-manager-access-usw2` 处于 `CREATE_COMPLETE`；所有 `xlb-lab-*` CloudFormation 历史栈为 `DELETE_COMPLETE`。只读查询确认无 `ManagedBy=xlb-node-lab` EC2、EBS、ENI、安全组、公网地址或 Scheduler，无 SSM managed instance，无 `XlbLab*` IAM role/instance profile；历史安全组 `sg-0db2cef785cbeeba3` 不存在。默认 VPC `vpc-00ded9986e9e37539` 的 us-west-2a 默认子网 `subnet-01b72ddfdcc197d20` 可用且经 main route table/IGW 出网；当时 AL2023 x86_64 最新 SSM 参数解析为 `ami-09f6e62a9fe578f92`（Owner `137112412989`、`available`）。当时没有执行 `--apply`：11-21 M5/M6 synthetic live harness 已通过，之后 peer-store/data-plane 文件无改动。该快照不证明当前资源状态，也不授权扩大公网入站或接入真实会员隧道。

日期：2026-11-19
状态（2026-11-20 更新）：原计划范围与 `$1` 预算上限已获批；实验 IAM 栈 `xlb-lab-access-usw2` 和单台 `t3.small` 节点栈 `xlb-lab-us-20261119-m5m6` 曾创建。M5 的 12 进程争 3 名额通过；旧 M6 证据不满足身份拒绝归因、有效 peer 重连及撤权最终回执等放行标准。清除 HTTP/HTTPS/ALL proxy 环境变量并设置 `NO_PROXY=*` 后，`ops/aws-cli sts get-caller-identity --profile xlb-ops` 返回 `arn:aws:iam::289069331089:root`。只读盘点显示节点栈仍为 `CREATE_COMPLETE`，其 EC2 实例 ID 仍列在栈资源中，但 EC2 `describe-instances` 无返回；相关 EBS 卷和 ENI 查询无结果；安全组 `sg-0db2cef785cbeeba3` 仍存在，且到期 Scheduler `xlb-lab-us-20261119-m5m6-expiry` 仍为 ENABLED，计划时间已过。实验 IAM 栈仍为 `CREATE_COMPLETE`，`XlbLabSsmRole`、`XlbLabExpiryRole` 与 `XlbLabSsmProfile` 均存在。因此节点资源栈和实验权限栈尚未完整回收。此次仅做只读查询，没有创建、删除或延长任何资源，未取得 M6 四项新证据。以下旧状态说明均为历史记录，当前结论以本段为准。

**最新复测（2026-11-21）**：按获批范围新建实验 IAM 栈与独立节点栈 `xlb-lab-us-20261121-m5m6`，单台 `us-west-2 t3.small`、60 分钟 TTL、预算上限 `$1`；EC2 两项状态检查转为 `ok`、SSM `Online`，安全组确认无入站且仅 TCP 443 出站。隔离 live harness 实测通过：12 个进程争 3 槽位接受数恰为 3；在活动容量有空余时，复制身份同时及错峰连接均由节点直接返回 `403`；另一独立合成 peer 可用；匹配撤权请求得到 `confirmed_test` 回执及非零最终上传/下载字节，撤权后原身份重连 `403`。这些是自动生成的两个不同 P-256 私钥合成 peer，不是两台会员真机或生产节点证据。测试结束后节点栈和实验 IAM 栈均已删除；节点为 `terminated`，卷、ENI、安全组、Scheduler、公网地址及实验 IAM 角色/profile 均只读核验不存在。本次仅为获批范围内创建/删除，无额外资源、入站规则或 TTL 延期。Harness 的空闲会话归零等待已从 15 秒调整为 1 分钟，以超过 Agent 35 秒 HTTP idle timeout；改后 live harness 通过。

本地计划复核：2026-11-19。`apps/node-agent` 已有离线 Go peer-store 核心和多进程容量测试（12 个进程争 3 个槽位）；本复核没有重复 AWS 只读盘点。

本地 harness 校准：隔离 Agent 新增 mTLS `GET /v1/test/status`，只暴露活动会话数与容量；M5 后等待活动会话归零，身份拒绝前确认有空位，并直接检查节点返回 `403`。本地测试通过，修改后尚未云端复验。

## 现状与可推进范围

- 用户本轮提供的 AWS 只读结果：`xlb-ops` root 身份为 `arn:aws:iam::289069331089:root`，EC2/SSM/CloudFormation/IAM/VPC 盘点权限通过；当前无 EC2 实例、无 SSM 托管实例；`xlb-node-manager-access-usw2` 为 `CREATE_COMPLETE`，`XlbNodeSsmRole` 与 `XlbNodeCleanupRole` 已存在；默认 VPC 为 `vpc-00ded9986e9e37539`。本轮未重复调用 AWS，也未执行任何云端写操作。此前记录的默认子网、路由及 AMI 信息仍须在获批执行前重新核对。
- **登录前会话状态（历史，2026-11-22）**：本轮早些时候 `ops/aws-cli sts get-caller-identity --profile xlb-ops` 返回 session expired；用户随后本人重新 `aws login`。当前登录后身份及资源状态以本文顶部“当前只读复核”为准。
- **登录前会话复核（历史，2026-11-22）**：此前的 session-expired 结果不代表重新登录后的状态；已在用户重新认证后重新只读盘点，未执行云写入。
- 已在执行前重新查询并核对 Amazon Linux 2023 x86_64 AMI：`ami-062e367aff5bc494b`，Amazon 发布、状态 `available`、创建于 2026-11-18，us-west-2。本次模板强制 IMDSv2；该 AMI ID 仅用于本轮实验，后续部署前仍需重新核对。
- **现有访问栈不能直接供 `ops/node_lab.py` 使用**：该脚本和 `ops/aws-node-lab.template.json` 要求 `XlbLabSsmProfile` / `XlbLabExpiryRole`，并将资源标记 `ManagedBy=xlb-node-lab`；现有 `XlbNode*` 角色和策略按 `xlb-node-manager` 标签授权。不要通过改标签、扩大现有角色权限或更新既有访问栈来绕过差异。
- **M5 本地与云端数据面**：本地 Agent 增加 loopback-only TLS 1.3/HTTP2 数据面与本机 SOCKS5 桥；设备证书身份绑定 node/peer/device/subscription 代数，节点容量原子预占，撤权关闭流并等待最终用量回执。离线测试及云端隔离节点 12 进程争 3 名额均通过。云端节点只运行 `isolated-test`，不是 Mihomo/TUN 或会员生产 Agent。
- **M6 跨设备凭证复用**：普通 Clash/Mihomo 不签署设备 challenge。本轮云端 harness 使用两个不同密钥的合成 peer；复制身份同时和错峰请求均观察到拒绝，但因未证明拒绝时节点有空余容量，不能据此证明身份校验。Harness 在 A peer 重连时收到 SOCKS reply `5` 并提前退出，未测试撤权回执、最终流量或撤权后拒连；需先让 M5 会话释放可观测，再重跑隔离验收。没有有效会员会话或两台独立真机，不能称会员链路验收。
- **实验 Agent 部署边界**：Linux/amd64 Agent 一次性构建包和 test mTLS 证书已准备，使用 SHA-256 `76967f3b8a5ff281f335ea5776137fcfdd4671df06649c77a867a199d8b9c46c`。包仅用于隔离节点，含临时服务端私钥，须经 SSM 回环端口转发传输并在测试后删除。Agent 只返回 `confirmed_test`，不生成会员 profile；Laravel 也尚无 subscription bind/rotate driver/outbox，不能接会员流量或称作生产 Agent。
- **生命周期顺序约束**：现有控制面先开通设备 peer；只有 peer 激活后，`SubscriptionCredentialService::ensureForDevice` 才创建/轮换第三方订阅 URL。因此初次 peer provisioning 不应依赖尚未存在的 subscription ID/token。建议 Agent `ensure peer` 只绑定设备身份、peer credential 和 device/peer generation；随后由独立幂等的 `bind/rotate subscription` 操作绑定 subscription ID、token hash 与 credential generation。自有 App 的 device proof 与第三方订阅 proof 也要分开定义，第三方普通客户端不能因拿到 URL 就绕过设备私钥校验。
- 当前 `ops/aws-node-lab.template.json` 只配置 EC2、无入站安全组、实例内到期 shutdown 和 Scheduler 终止，不会安装 Node Access Agent。获批创建节点也不能跳过 Agent 构建、校验摘要与通过 SSM 的受控部署步骤。

## 建议资源

| 资源 | 建议配置 | 用途与边界 |
| --- | --- | --- |
| 区域/VPC | `us-west-2` / `vpc-00ded9986e9e37539` / `subnet-01b72ddfdcc197d20` | 使用现有默认 VPC 的公网子网，不改 VPC、路由表或网关 |
| EC2 | 1 台 `t3.small`，Amazon Linux 2023 x86_64，标准 CPU 积分 | 2 vCPU、2 GiB；为 Agent 与短时并发测试留出比 `t3.micro` 更合理的内存余量 |
| 根盘 | 12 GiB 加密 gp3，实例终止时删除 | 只放临时 Agent 与测试状态；不存生产数据 |
| 安全组 | 新建 1 个；入站规则为空；出站仅 TCP 443 到公网 | SSM、固定来源下载和受控 HTTPS 测试；不开放 SSH 或 VPN 公网端口 |
| 公网 IPv4 | 使用子网自动分配的临时地址，不申请 EIP | SSM Agent 主动连接 AWS；按小时计费，删实例后释放 |
| 到期调度 | 1 个 EventBridge Scheduler 定时 `TerminateInstances` | 计划 60 分钟到期，另有实例内 shutdown→terminate 兜底；调度可能延迟，不是账单硬上限 |
| 实验权限栈 | `xlb-lab-access-usw2`：2 个专用 IAM Role + 1 个 Instance Profile | 与 `xlb-node-manager-access-usw2` 隔离；验收结束后在无节点依赖时删除 |
| 节点栈 | `xlb-lab-us-20261119-m5m6`（创建时再保证唯一） | 仅创建实验 EC2、安全组和 Scheduler；CloudFormation 失败时 `OnFailure=DELETE` |

建议标签按现有 `node_lab.py` 固定值执行：`Project=xlb`、`Environment=test`、`ManagedBy=xlb-node-lab`。实例另带 `NodeId=xlb-lab-us-20261119-m5m6` 与 `ExpiresAt=<UTC>`；根卷继承实验标签。禁止给生产栈或 pd01/pd02 添加这些标签。

本计划采用 `t3.small`。若本地 Agent/客户端负载测试表明 `t3.micro` 足够，可在申请执行前调整规格；不得在测试中临时升配或追加节点而不重新确认费用和资源范围。

## 费用估算

以下是预算估算，不是 AWS 账单报价；按 us-west-2 Linux On-Demand 的常见公开基准估算，创建当天应重新核价：

| 计费项 | 估算单价 | 60 分钟估算 |
| --- | ---: | ---: |
| `t3.small` EC2 | 约 `$0.0208/小时` | `$0.0208` |
| 自动分配公网 IPv4 | 约 `$0.005/小时` | `$0.0050` |
| 加密 gp3 根盘 12 GiB | 约 `$0.08/GB-月` | 约 `$0.0013` |
| Scheduler 单次到期调用 | 约 `$1/百万次调用` | 低于 `$0.00001` |
| CloudFormation、基础 SSM 管理 | 无单独栈创建费；标准 SSM 层通常无节点附加费 | `$0`（不含可选高级层/日志） |
| Internet 数据传输 | 依账户聚合免费额度、目的地与实际字节计费 | 不作固定承诺 |

合计约 `$0.027/小时`，60 分钟约 `$0.03`，未含税、数据传输、可选日志和账单舍入。建议本次操作预算上限按 `$1` 预留；这只是人工预算，不是 AWS 硬支出封顶。保持请求极小，不跑带宽压力或长时间下载。官方价格页：[EC2](https://aws.amazon.com/ec2/pricing/on-demand/)、[VPC IPv4](https://aws.amazon.com/vpc/pricing/)、[EBS](https://aws.amazon.com/ebs/pricing/)、[EventBridge](https://aws.amazon.com/eventbridge/pricing/)、[Systems Manager](https://aws.amazon.com/systems-manager/pricing/)；账单可能延迟，TTL 仍是主要资源成本保护。

## IAM 与 `CAPABILITY_NAMED_IAM` 审批范围

`CAPABILITY_NAMED_IAM` 是 CloudFormation 对“模板将创建具名 IAM 资源”的显式确认参数，不会自行授予 IAM 权限。

1. 仅在单独创建 `xlb-lab-access-usw2` 时传入 `CAPABILITY_NAMED_IAM`。该栈仅创建 `XlbLabSsmRole`、`XlbLabSsmProfile`、`XlbLabExpiryRole`；不更新/覆盖现有 `xlb-node-manager-access-usw2`，不创建用户、访问密钥、生产角色或管理员策略。
2. 操作身份需要对实验权限栈精确名称拥有 CloudFormation 创建、读取和删除权限；IAM 管理动作应约束到上述两个具名 Role 和一个 Instance Profile，包括创建/标记角色、附加指定 `AmazonSSMManagedInstanceCore`、写入模板内到期角色策略、创建/关联实例配置文件。
3. `iam:PassRole` 仅允许把 `XlbLabSsmRole` 交给 `ec2.amazonaws.com`，以及把 `XlbLabExpiryRole` 交给 `scheduler.amazonaws.com`。到期 Role 仅能在 `us-west-2` 终止同时具有 `Project=xlb`、`Environment=test`、`ManagedBy=xlb-node-lab` 标签的实例；信任策略限定本账户和 default schedule group。
4. 节点栈 `xlb-lab-us-*` 不包含 IAM 资源，不传 `CAPABILITY_NAMED_IAM`；其操作权限只覆盖该实验栈、实验标签资源、实验日志/调度读取及上述精确 `PassRole`。不得用 `*` 扩展到 `XlbNode*`、生产资源或其他区域。
5. `XlbLabSsmRole` 附加的 AWS 托管 SSM 策略内部存在较宽的资源范围；本方案只接受它用于临时实验实例，不将其描述为逐资源最小权限。权限边界和 SCP 需允许上述精确动作。创建前先做 IAM policy simulation/CloudFormation validate；验证失败就停，不扩大范围。
6. 用户已批准上述精确实验 IAM 栈、创建 1 台 `t3.small` 最长 60 分钟的节点栈、预算预留 `$1`、测试后删除节点栈并核查残留，以及删除实验 IAM 栈。执行前仍须完成 Agent 数据面实现与清单；未通过检查前不执行 AWS 写操作。

## 建设与验收步骤

### A. 节点创建前，不产生云费用

1. 先补齐 Agent wire contract：统一 Laravel ensure/revoke payload；peer provisioning 与后续 subscription bind/rotate 的分离契约；subscription、peer、device generation 的含义；challenge/authorization 请求响应、幂等键、超时重试及数据面提交/撤回语义。未经授权的连接不能进入代理数据面。
2. 已实现 loopback-only TLS 1.3/HTTP2 TCP 数据面、逐设备证书 peer 校验、节点会话容量预占、流关闭与最终流量计量，并通过本地 race/集成测试；本轮云节点只用于隔离实测，不构成生产故障恢复或控制面闭环验收。
3. 隔离 test CA 与 Agent 服务端/管理端证书已在仓库外生成，Linux/amd64 Agent 包 SHA-256 已固定。临时包经 SSM 端口转发传输；私钥不进入命令参数、仓库或文档，结束后销毁。生产 mTLS 凭证仍待受控密钥渠道提供。
4. 准备两个互不共享私钥的 proof-capable 客户端身份和可复现测试 harness；准备脱敏测试数据。普通 Clash Verge/Mihomo 只可作为“不能证明设备身份”的负例，不能列为严格限设备验收通过。
5. 为 `aws-node-lab.template.json` 准备可审计的 SSM 部署包和 SHA-256；节点侧只在 `127.0.0.1` 监听 Agent 管理 API。若 M6 要验证真实 VPN 隧道，还需要另行批准最小来源 IP /32 的数据面入口变更；本计划的无入站节点只覆盖 SSM 转发的 Agent API。
6. 已核验节点模板、Amazon Linux 2023 AMI、SSH/公网入站关闭、TCP 443 egress、60 分钟双重 TTL、清理策略和隔离回收角色策略模拟。只有这些本地执行前检查通过后才创建获批 IAM/EC2 栈。

### B. 获批后创建并验证 SSM 通道

1. 已重新只读确认实验权限栈/角色名不存在冲突，目标 us-west-2a 子网经 IGW 出网，Amazon Linux 2023 x86_64 AMI 为 available；两模板 `validate-template` 通过。回收角色策略模拟：实验标签允许、错误 Project 标签隐式拒绝。
2. 先创建独立实验 IAM 栈，并传 `--capabilities CAPABILITY_NAMED_IAM`。确认 `CREATE_COMPLETE`、输出中的 Instance Profile/到期 Role ARN 与上方精确名称一致。
3. 生成全新的 UTC 到期时间，运行 `ops/node_lab.py create` 的默认 plan 并复核账号、区域、栈名、标签、子网、AMI、规格、角色、TTL。确认后才由用户明确授权的执行步骤加 `--apply` 创建 60 分钟节点栈。
4. 每 15 秒查询 EC2 状态与 SSM 管理状态，最多等 5 分钟；确认 EC2 checks 正常、SSM `PingStatus=Online`、实例和卷标签正确、安全组无入站且只有 TCP 443 出站。未在期限内就绪则立即删栈，不延长 TTL。
5. 用 `ops/aws-cli ssm start-session --target <instance-id>` 验证交互会话。此链路只通过 AWS SSM，不开 SSH，也不改本机系统代理。

### C. Agent mTLS 端口转发

Agent 只监听节点 `127.0.0.1:9443`。另开终端执行：

```bash
ops/aws-cli --profile xlb-ops --region us-west-2 ssm start-session \
  --target <instance-id> \
  --document-name AWS-StartPortForwardingSession \
  --parameters '{"portNumber":["9443"],"localPortNumber":["19443"]}'
```

在本机第二个终端通过 `https://127.0.0.1:19443/healthz` 使用隔离 test CA 和 client cert 验证 TLS、Agent 身份及健康状态；禁止 `curl -k`。若本机端口冲突，改用另一个仅本机监听的高端口。停止 session 后确认该端口不可达。所有请求使用稳定 ID，日志只记 request/node/peer ID 与状态，不打印凭证、私钥、profile 或订阅 URL。

### C.1 生成短期 M6 测试证书包（本地，仅在隔离节点 plan 已批准后使用）

`apps/node-agent/cmd/node-lab-certificates` 只接受由 KMS `GetPublicKey` 导出的 P-256 DER 公钥文件；它不会调用 AWS。用项目包装器导出公钥，再由本地工具签发测试 CA 下的 Node Agent server certificate 和 admin mTLS client certificate：

```bash
PUBLIC_KEY_DIR="$(mktemp -d "${TMPDIR:-/tmp}/xlb-kms-public-key.XXXXXX")"
chmod 700 "$PUBLIC_KEY_DIR"
ops/aws-cli --profile xlb-ops --region us-west-2 kms get-public-key \
  --key-id "$KMS_KEY_ARN" --query PublicKey --output text \
  | python3 -c 'import base64,sys; sys.stdout.buffer.write(base64.b64decode(sys.stdin.read()))' \
  > "$PUBLIC_KEY_DIR/node-kms-public-key.der"
(cd apps/node-agent && go run ./cmd/node-lab-certificates \
  --kms-public-key-der "$PUBLIC_KEY_DIR/node-kms-public-key.der" \
  --kms-key-arn "$KMS_KEY_ARN" --node-id "$NODE_ID" --node-public-ip "$NODE_PUBLIC_IPV4")
rm -rf "$PUBLIC_KEY_DIR"
```

工具生成 owner-only 临时目录、manifest 和与 CA 同源的 `runtime.json`；Node Agent leaf 的公钥与 KMS 公钥相同，SAN 同时覆盖节点公网 IPv4 与 `127.0.0.1`，EKU 同时包含 ServerAuth 与 ClientAuth，以便同一 KMS identity 可用于 Agent inbound TLS 和 production-shaped quota-authority outbound mTLS，证书有效期 2 小时；临时 CA 私钥不落盘，admin client key 为 mode `0600`。manifest 记录 KMS ARN、node ID、SAN 与文件名。证书及 CA 仍标记为隔离测试用途，测试结束后删除生成目录；不得把测试证书复制到生产配置或提交仓库。

完成生成后、制作部署包前必须用同一目录运行内置校验器；只有退出码为 0 才能继续：

```bash
(cd apps/node-agent && go run ./cmd/node-lab-certificates verify \
  --directory "$CERT_DIR" \
  --kms-public-key-der "$PUBLIC_KEY_DIR/node-kms-public-key.der" \
  --kms-key-arn "$KMS_KEY_ARN" --node-id "$NODE_ID" --node-public-ip "$NODE_PUBLIC_IPV4")
```

校验会比较当前 KMS 公钥、manifest/node identity、服务端证书签发链及 SAN/EKU、admin client cert/key 配对，以及 runtime 中 endpoint/CA 与本目录的一致性。部署 tar 包从此目录原样选取 runtime/server chain/CA；health 和 Android runner 的 admin cert/key/CA 也必须继续引用此目录。记录部署 tar 的 SHA-256，并与节点侧上传后的独立 hash 回执对照，同时核对 manifest 的 node ID；不要再次运行生成器并只替换部分文件。

**证书一致性不变量**：一次节点窗口只生成一次证书目录，并将这个目录作为本次验收唯一来源。节点部署包的 `node-server-chain.pem`、`ca.pem` 和 runtime 中 `bridge_server_ca_pem` 必须从该目录生成；管理 health 与 Android runner 的 `ca.pem`、`admin-client.pem`、`admin-client-key.pem` 也必须来自同一目录。生成包后若需重建证书，必须同步重建 runtime/节点包并重启 Agent，不能只替换本机的 CA/admin 文件；每次 health 握手都要使用当前 Agent 实际加载的 CA 和 admin identity。将完整 bundle 的 SHA-256 与 `node-lab-certificates` manifest/node ID 对照后再部署。证书来源或 fingerprint 不一致时停止健康/Android 验收，不能用关闭证书校验绕过。

**Node ID 与 peer-store 状态不变量**：CloudFormation `NodeId` 是 `xlb-lab-...` 资源标签/栈名，用来 inventory 与回收；Android `MemberDeviceProof` 要求协议 `node_id` 为 UUID。证书 manifest、`runtime.json` 的 `node.id`、`NODE_AGENT_NODE_ID`、Android runner 的 node ID 及所有 ensure/revoke 请求必须逐字相同的 UUID；不得将 stack label 填入协议字段。Node Agent peer-store 文件也绑定 node ID 和 capacity，沿用旧 stack-label peer-store 路径会在打开时 fail closed（`invalid node peer request`），不会自动迁移。首次部署应按协议 UUID 使用专属空 peer-store 路径；只有明确核实该 UUID 的隔离状态可丢弃后，才可初始化空状态文件。修改 node ID 时不要覆盖、删除或复用旧状态；先保留旧状态供核查，为新 UUID 选择不同状态路径，再通过 Node Agent 启动回执和 mTLS `/healthz` 验证加载值。没有健康回执前不要启动 Android instrumentation。此隔离测试身份规则不得改成接受非 UUID 或放宽生产设备证明。

运行 Android remote-node instrumentation 前保持该 SSM session 活动，并将启动器的 control origin 设为 `https://127.0.0.1:19443`。Android runner 会在专用 AVD 上建立 `adb reverse tcp:19443 tcp:19443`，结束后清理自己创建的映射；若该 AVD 已有本地端口映射则拒绝覆盖。节点 TLS leaf 需同时包含数据面公网 endpoint 与 `127.0.0.1` SAN，Android 才能在 SSM 转发的管理连接上验证同一 CA 下的节点身份。之后通过 `apps/android/scripts/test-remote-node-agent-member-tun-emulator.sh` 提供 serial、node ID、control origin、bridge endpoint、节点公网 egress IPv4，以及 CA/管理 client cert/key 文件路径。测试材料只在临时主机目录和专用 AVD app cache 短暂存在，runner 退出时清理。

### D. M5/M6 实测门

- **M5 并发原子性**：在 Agent 状态存储设置确定的节点容量，使用不同 peer 和签名 challenge 进行屏障同步并发开通（本轮配置为 12 个进程争 3 个名额）。验收成功数必须恰为 3；重复 request ID 只产生一个 peer；超时后用同 ID 重试得到原结果；Agent 多进程并发与重启后检查仍无超卖。保存脱敏 request/receipt 清单和持久状态计数。
- **M5→M6 隔离**：不得只等待客户端进程退出就假定节点槽位已释放。隔离 Agent 的 mTLS `GET /v1/test/status` 仅返回活动会话数与容量；harness 必须等 M5 后活动数归零，且在复制身份请求前确认仍有空余容量。只有节点返回 `403` 且活动数不增加才算 proof 拒绝；`409 capacity` 或 SOCKS 通用失败不算。该 endpoint 不返回 peer 信息，仅隔离测试服务提供。
- **本轮隔离状态探针**：Agent mTLS 管理端新增 `GET /v1/test/status`，仅返回 `active_sessions` 与 `capacity`，不返回 peer 标识。Live harness 使用它确认 M5 会话归零、复制身份请求前有空位，并检查节点直接返回 `403`；`409 capacity` 与 SOCKS 通用失败都不算身份拒绝。修改后本地测试通过，尚未云端重跑。
- **M6 同时复制**：通过隔离有效会员会话建立设备 A 的独立 peer/凭证。将 A 的订阅 URL 与 peer 凭证复制到身份 B，但用 B 的另一私钥、设备 ID 和 peer ID 发起连接；在确认有空余名额的条件下，服务端必须明确因 proof/peer 身份不匹配而拒绝，A 的会话仍按预期工作。
- **M6 错峰复制**：A 断开并确认槽位已释放后，B 再使用同一复制凭证；仍必须明确因身份不匹配而拒绝。随后撤权 A，先验证状态为 `revocation_pending` 且无“已断流”声明；提交匹配 node/peer/request/generation 的回执并核对最终流量单调，之后再次尝试必须拒绝。
- M6 真实会员链路需要隔离有效会员会话和可撤销设备；身份 B 必须由第二台设备或独立 proof-capable 客户端实例产生。单进程伪造、管理员演示线路、账号级订阅链接和 stock Clash 均不能替代这些证据。
- 通过 SSM/端口转发的 Agent 验收不等于公网 VPN 隧道、数据面并发限制、国内运营商质量、Android/iOS TUN、Windows/macOS 或第三方客户端完整验收。本计划当前不开放任何 VPN 公网入站。

### E. 到期与资源回收

`node_lab.py` 的 EventBridge Scheduler 到期动作是终止 EC2 实例，不是自动删除 CloudFormation 整栈；调度可能有分钟级延迟，不是精确的硬账单上限。实例内 shutdown→terminate 是第二道兜底；二者都不代替整栈清理。测试提前结束时立即运行该节点的 `node_lab.py delete` plan，核对节点栈标签和资源类型，再经获批步骤执行删除。

等待节点栈 `DELETE_COMPLETE`，逐项确认 EC2 已终止、gp3 根卷、ENI、安全组、Scheduler 不再存在，临时公网 IPv4 已释放；随后确认无其他 lab 节点依赖，再删除精确的 `xlb-lab-access-usw2` IAM 栈并核对两个实验 Role 与 Instance Profile 消失。CloudTrail 记录到期调用；账单延迟，不能声称费用已归零。任何释放检查失败都按未释放告警并继续核查，不能只把后台状态改成 released。

### 本轮实际回收异常

2026-11-19 02:58 UTC 前的最后一次成功盘点看到实例 `i-09e469b6e3501b495` 仍为 `running`，节点栈和实验 IAM 栈均为 `CREATE_COMPLETE`。TTL 过后于 03:06 UTC 尝试删除节点栈，`xlb-ops` 返回 `ExpiredToken`，AWS 未接受删除请求；当时未切换或轮换身份。该段仅保留故障发生时的历史证据。2026-11-21 已按本计划获批范围重新盘点、复测并完成独立栈回收，最新实测及无残留证据见本文顶部“最新复测”；不得将 11-19 的旧栈 ID 与本次栈混为一谈，也不声称账单最终结清。

## 尚需用户/外部提供

1. local/testing 隔离会员会话可由仓库沙箱自给，不再是外部依赖；真机会员链路要覆盖退款/撤权时仍需有效测试权益与线路，账号凭据不得进入报告或仓库。
2. 生产专用 mTLS client cert/key/CA 的受控密钥注入条件（不进仓库或聊天）；隔离节点使用一次性 test CA。
3. 两个当前 Android installation 的身份前置已于 2026-11-22 核实完成：ALT-AN00 与 VOG-AL10 各有不同 installation ID、registered 状态、P-256 公钥指纹和 `bound_at`；SQLite 共 4 条记录，较早两条保留，不需要第三台手机。未解决的是会员真机凭证复制拒绝、真实 member profile/线路/隧道及匹配撤权回执；当前两机均显示服务线路不可用。普通 Clash Verge 不满足挑战签名条件；云端 synthetic peer harness 的两个合成密钥只证明隔离协议拒绝复制身份，不替代会员实机数据面证据。
4. 若验收目标扩展到公网 VPN/TUN 或运营商质量，另行确认测试源 IP /32、协议端口和开放时限；本计划的 SSM-only 节点没有公网入站。
5. iOS 验收范围、真机和代码签名/分发条件。

2026-11-21 `ops/aws-cli sts get-caller-identity --profile xlb-ops` 和隔离节点实测为历史证据。2026-11-22 用户重新 `aws login` 后 wrapper STS 只读验证成功；当前 inventory 显示 lab 资源已回收、既有 node-manager access 栈保持不动，详见本文顶部。11-21 synthetic peer live harness 已通过，peer-store/data-plane 相关文件其后未改，本轮没有为重复验收重建栈。当前两机身份/公钥绑定已核实，但会员真机线路、凭证复制拒绝、隧道和匹配节点撤权回执仍未验收；生产 mTLS 凭证、安全区适配和 iOS 验收未完成。生产签发保持关闭；合成测试回执不代表真实会员节点撤权；未取得对应真实节点回执前不宣称断流或严格限制真实客户端设备，不宣称可以发布。
