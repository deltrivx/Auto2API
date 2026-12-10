# 更新日志

本文件记录每个版本的变更。发布时由 CI 截取对应版本段落作为 Release 说明。

> 说明：v1.0.7 – v1.2.16 的条目缺失，此处从 v1.2.17 起重新按版本记录。

## v1.2.87

### 移除
- 前端物理删除支付/订阅/兑换/优惠码模块，不再保留用户不可见的死文件：
  - 删除 `components/payment`、`components/admin/payment`、`components/admin/subscription`、`stores/payment.ts`、`stores/subscriptions.ts`、`types/payment.ts`、`utils/rechargeBonus.ts`、`utils/siteBillingMode.ts`。
  - 删除充值/兑换/订单/订阅/支付结果/微信支付回调等用户端与管理员端视图，以及对应 API 客户端 `api/payment.ts`、`api/redeem.ts`、`api/subscriptions.ts`、`api/admin/payment.ts`、`api/admin/redeem.ts`、`api/admin/subscriptions.ts`、`api/admin/promo.ts`。
  - 路由与守卫清理支付/订阅拦截分支、`requiresPayment`/`requiresSubscription` meta 字段、支付回调路径白名单与订阅相关预加载。
  - 管理端设置页删除支付标签页、支付服务商管理、充值赠送、站点计费模式区块及其表单字段与提交负载；佣金记录表移除支付方式列。
- 后端清理 OAuth 优惠码链路：删除 `captureOAuthPromoCode`、`readOAuthPromoCode`、`clearOAuthPromoCodeCookie`、`pendingOAuthPromoCode` 及 pending session 中的 promo 写入，OAuth 登录不再透传促销码；同步删除优惠码状态常量与开关函数引用。

### 修复
- 修正 `apiError` 注释中的假 i18n 键引用，前端 i18n 完整性校验恢复通过。
- 账户弹窗「1 个月 / 1 年」文案改用通用 `common.oneMonth` / `common.oneYear`。

### 说明
- `vue-tsc --noEmit` 无类型错误；`go build ./...` 通过。前端产物由 GitHub Actions 云端构建，不在本地构建。

## v1.2.86

### 移除
- 后端彻底物理删除计费/支付/订阅/兑换/余额体系的实现残留，不再只隐藏入口：
  - handler 层移除支付配置与支付宝/微信支付接口、用量响应中的订阅字段、用户平台配额与余额历史接口、优惠码与邀请码校验接口及其路由。
  - service 与 repository 层删除订阅、促销码、兑换码、支付订单相关服务与仓储；计费资格校验、在途预留签名去掉订阅参数，网关只走余额扣费路径。
  - 依赖注入层删除上述服务的注册与清理条目，重新生成 `wire_gen.go`；路由层删除支付路由文件与订阅服务注入。
  - DTO 层删除 `UserSubscription`、`RedeemCode`、`PromoCode`、支付超时等死类型与字段；设置项删除优惠码开关及支付超时配置，前后端不再暴露。
- 测试：删除与已下线能力强耦合的用例（支付路由限流、订阅在途预留、平台配额、OAuth 邀请码/促销流程等），其余用例按新签名修正。

### 说明
- `go build ./...` 通过（RC=0）；`go vet ./...` 仍存在少量与本次改动无关的历史用例编译问题（基线同样失败），不影响构建与发布。

## v1.2.85

### 移除
- 后端下线支付、卡密兑换、订阅、优惠码、用户平台限额、余额改额与余额历史相关路由，Auto2API 回归纯网关形态。
- 清理接口契约测试中已下线的订阅与兑换端点断言。

### 前端
- 删除充值、兑换、订阅、购买、订单与支付结果页路由，以及侧边栏、顶栏对应入口与余额/订阅展示。
- 管理端用户页移除余额列、平台限额列及相关弹窗、充值提现与余额历史入口。
- 个人中心移除余额预警通知卡，仪表盘移除兑换码入口。

## v1.2.84

账号积分/余额的显示方式与四通道账户行为全面对齐 Magpie，并删除两张遗留的本地积分/限额表。

- 前端：账号积分弹窗顶部改为 Magpie 口径——主值显示剩余额度，次行显示「已用 / 总量 · 已用百分比」与「剩余百分比」；Trae 双站点取上游 `limit`/`used`，WorkBuddy 由积分包汇总 `used`/`total`
- 前端：账号列表积分单元格同步补一行「已用 / 总量 · 百分比」，与弹窗同一套算法，避免列表与详情两套数字
- 前端：积分类型分组行补充该组已用占比，口径对应 Magpie `quotas.json` 的 `window.used`
- 后端：删除 `user_platform_quotas` 与 `workbuddy_credit_history`（迁移 268）。前者是本地「用户×平台限额」，与上游额度窗口重复；后者是按天积分汇总，趋势改由 `usage_logs` 实扣金额聚合
- 后端：`HasUserPlatformQuotaLimit` 不再 fail-safe 返回 true，缓存未命中即视为不限额，避免向已删除的表持续写脏集；仓储读写遇到表不存在时静默退化为空结果
- 影响：用户管理页的平台限额配置不再生效（功能整体下线），积分与余额一律以上游额度为准

## v1.2.83

计费与积分口径完全对齐 Magpie，删除全部本地估算逻辑。

- 依据：实测 Magpie `usage.jsonl` 的 `credits` 字段直接取上游返回值（workbuddy `glm-5.4`/`glm-5.3` 上游 `credit=0.01` 即记 0.01；上游未给 credit 的 `auto`/`glm-5.3-flash` 记 0；trae-cn 记录的是上游结算积分），Magpie 侧不存在 token × 单价的估算
- 后端：删除积分档位表 `creditTiers` / `creditTierFor` / `creditTierCost` / `creditTierUSD` / `trimModelSuffix` / `isTraePlatformName`，`credit_tiers.go` 仅保留 `creditsPerUSD` 与 `isOwnedCreditPlatform`
- 后端：自有平台（WorkBuddy 国内/国际、Trae 国内/国际）出账只认 `UpstreamCredits`；上游未返回本次积分时 `total_cost` / `actual_cost` 一律记 0，不再用档位兜底填补
- 后端：模型广场不再用档位表生成单价，价格表查不到时保留空值展示，避免展示与扣费两套数据
- 影响：上游未返回单次积分的模型将显示 0 积分消耗，与 Magpie 行为完全一致

## v1.2.82

流式路径补齐上游积分透传。

- 后端：通用 usage 提取 `openAIUsageFromGJSON` 增加 `credit` / `credits` 读取并写入 `UpstreamCredits`
- 修复：v1.2.81 只覆盖了非流式路径，WorkBuddy 流式请求仍按档位表估算（实测 in=23/out=3 应扣 0.01 credits，账单却是 0.0177）
- 现状：Trae 与非流式 WorkBuddy 已严格对齐上游；上游不给结算记录的场景（Trae 国际站结算为空、WorkBuddy 国际站无单次 credit）仍按档位表兜底

## v1.2.81

计费口径改为「上游真实扣减积分优先」，不再用本地档位表估算，彻底对齐上游数据。

- 后端：`OpenAIUsage` 新增 `UpstreamCredits`，承载上游本次请求真实扣减的积分
- 后端：Trae 路径把上游结算读数 `settled.Credits` 写入 `UpstreamCredits`；此前只取它的 token 数，积分靠档位表反推，输出档位与上游相差约 3 倍
- 后端：WorkBuddy 路径解析上游响应 `usage.credit`（实测 `glm-5.3` in=13/out=8 返回 `credit=0.01`），写入 `UpstreamCredits`
- 后端：`openai_gateway_usage.go` 对自有积分平台优先用 `UpstreamCredits ÷ 100` 出账；拿不到上游积分时才退回 `creditTierUSD` 档位估算
- 说明：Magpie 侧不记录单次积分，仅按 `creditsOf`/`usageOf` 做模型倍率与额度窗口判断，`usage.jsonl` 无 credits 字段，故对齐基准取上游接口返回值

## v1.2.80

自有积分平台（WorkBuddy / Trae 双站点）的计费口径改为对齐上游官方积分，Auto2API 只做网关、不赚差价。

- 后端：新增 `creditsPerUSD`（1 美元 = 100 积分）与 `creditTierUSD`，把上游积分成本折算成美元
- 后端：`openai_gateway_usage.go` 对 `workbuddy_cn` / `workbuddy_intl` / `trae_cn` / `trae_intl` 一律按上游积分档位表计价，客户实扣 `ActualCost` 与上游成本 `TotalCost` 同时取 `积分 ÷ 100`。此前只有在前序链路算出 0 时才用档位表兜底，常规请求走通用美元价格表，实扣长期低于上游真实扣掉的积分
- 口径核对：Trae 国内站一次 `DeepSeek-V4-Flash` 调用（in=88 / out=9）上游结算 `credits=0.0108`，档位表折算 `0.010666` 积分，误差在 1.3% 内，说明档位表即上游官方价
- 倍率：分组与账号的 `rate_multiplier` / `image_rate_multiplier` / `video_rate_multiplier` / `peak_rate_multiplier` 保持 1，不叠加任何加价

## v1.2.79
修复系统配置「保存设置」必然失败的 400 `unknown platform`，并把阈值平台清单收敛到自有平台。

- 后端：`AllowedSchedulingThresholdPlatforms` 纳入 Trae 双站点（`trae_cn` / `trae_intl`），与 WorkBuddy 双站点一并按「积分包余量即用量窗口」纳入自动停调阈值
- 后端：`validateAndNormalizeAccountSchedulingThresholds` 改为忽略已下线平台的残留键。旧版前端 bundle 会全量提交 `openai` / `anthropic` / `grok` / `kimi` / `zhipu` / `minimax` / `opencode_go` / `command_code` 八个历史平台，此前任一个键都会让整页保存被拒
- 后端：`defaultAccountSchedulingThresholds` 改为由平台白名单派生，白名单新增平台自动获得 100 的默认阈值，不再手工维护第二份清单
- 前端：`SCHEDULING_THRESHOLD_PLATFORMS` 与后端白名单同源，收敛为 `workbuddy_cn` / `workbuddy_intl` / `trae_cn` / `trae_intl`，设置页不再提交下游不认识的平台键

## v1.2.60

过滤 Trae 的 custom_model 占位符，并补上按渠道批量同步最新支持模型。

- 后端：`parseTraeModelCatalog` 过滤上游的 `custom_model_*` 占位符（与 Magpie 口径
  一致：名字前缀 + `is_custom_model` 标记）。上游在 `show_custom_model=true` 时会把
  它们一并返回，平台此前只发请求没做过滤，于是 `model_mapping`、模型广场、渠道
  定价里都混进了 21 个实测全部 502 的模型名
- 后端：新增 `trae_channel_sync.go`，按渠道取全部账号上游目录的并集，写回每个账号
  的 `model_mapping` / `model_dev_names` / `model_functions` 并落库。此前
  `persistTraeModels` 明确「只缓存目录，不改 model_mapping」，账号的模型列表只能
  逐个手动同步，账号一多就会长期模型不全，并连带缺渠道定价
- 后端：新增 `POST /api/v1/admin/accounts/models/sync-channel`，管理员可按渠道
  一次性对齐全部账号
- 后端：新增 `trae_catalog_sync_service.go`，定期按渠道同步，模型集合真的变化时
  记录变更集供公告使用
- 前端：「同步最新支持模型」改为先实时拉一次上游目录再覆盖选择。此前它直接用
  落库缓存覆盖，而缓存只在点「同步上游支持的模型」时才刷新，会拿到旧目录——新
  上线的模型不在里面、已下线的模型还留着，与按钮名字和「重置为当前最新可用」的
  语义不符

## v1.2.58

修正 Trae 用量虚高、模型不可用误报 502，以及模型广场与仪表盘的单位/排版问题。

- 后端：新增 `trae_billing_usage.go`，在一次对话结束后按 `session_id` 向 Trae 商业
  用量端点（`/api/v1/commercial/get_session_usage`）读取已结算的 credits 与真实
  token 计数。Trae 把一次会话的多个轮次记在同一条记录里，SSE 的 `token_usage` 与
  计费端点读数都是**会话累计值**，平台原先直接采信，导致每轮都把整段历史重复记
  一遍（单次请求被记成 24 万 token，平台记账比上游实际扣减高出约 4.75 倍）。现按
  `uid|session` 记住上次读数作基线，本轮用量取两次读数之差；读数未前进则重试，
  回退视为新周期重置基线；拿不到份额时才沿用 SSE 计量
- 后端：新增 `trae_model_unavailable.go`，识别上游「the model X is not available
  to this account」，直接回 404 `model_not_found`。此前这类错误被包成账号级
  failover，网关把池内账号逐个重试一遍后回含糊的 502
- 后端：模型广场改为按分组内可调度账号的 `model_mapping` 并集过滤模型，不再按
  渠道声明的 `SupportedModels` 全量展示（上游对部分账号收起的模型会出现在广场上，
  实际调用却失败）；分组未绑账号时保留渠道声明
- 前端：管理员仪表盘的消费金额统一带美元符号，新增 `formatUSD`；「实际消费」标签
  由「积分」改为「美元」，与渲染单位一致（平台内部 cost 与 LiteLLM 定价同源，
  1 美元 = 100 积分只是 Trae 额度的展示折算率）
- 前端：模型广场价格表改 `table-fixed` 并重新分配列宽（合计 100%），长模型名截断
  不换行、徽章 `shrink-0`，消除同一屏里行宽忽宽忽窄、模型名换行的问题

## v1.2.56

为 WorkBuddy / Trae 补上后台 token 自动刷新，并去掉 Trae 账号编辑里语义重复的模型同步按钮。

- 后端：新增 `WorkBuddyTokenRefresher` 与 `TraeTokenRefresher`，注册进
  `TokenRefreshService` 后台刷新器（`workbuddy_cn` / `workbuddy_intl` /
  `trae_cn` / `trae_intl`）；Trae 账号此前没有后台续期，access_token 过期后
  上游直接返回「登录态已失效，请重新授权」，账号静默不可用
- 后端：移除 Anthropic / OpenAI 的后台刷新器与 wire 注入（库中已无这两个平台的
  账号），避免无意义的候选扫描与上游调用；手动刷新端点保持不变
- 后端：`token_cache_key.go` 补 `WorkBuddyTokenCacheKey` / `TraeTokenCacheKey`，
  刷新走分布式锁串行化（WorkBuddy 一次刷新会同时轮换 access 与 refresh，
  旧 refresh 立即作废）
- 前端：Trae 账号编辑保留「同步最新支持模型」与「同步上游支持的模型」两个按钮，
  与 WorkBuddy 一致各司其职——前者读 `accounts.extra.trae_models_cache` 落库缓存、
  覆盖选择（用于清理已下线模型），后者实时拉上游目录、增量并入并回写缓存

## v1.2.55

为 Trae 账号模型目录增加落库缓存，让两个同步按钮的数据源真正分离。

- 后端：新增 `accounts.extra.trae_models_cache`（模型清单、`updated_at`、来源），
  `SyncTraeUpstreamModels` 实时拉取成功后写回缓存
- 后端：`TraeAccountModels` 改为优先读缓存；缓存为空时由模型列表接口现场同步
  一次并写回，不再每次请求都打上游
- 前端：同步上游成功后重新加载模型列表，「同步最新支持的模型」随缓存刷新
- 新增缓存读写与 JSONB 兼容单测

## v1.2.53

移除主界面的版本回退能力，补齐 Trae 账号模型配置，并让 Release 说明自动生成。

- 前端：删除版本弹窗中的“版本回退”入口、面板、手动回退命令；同步移除回退相关
  文案与过渡样式
- 后端：删除 `Rollback` / `ListRollbackVersions` / `RollbackToVersion` 服务与
  `GET /admin/system/rollback-versions`、`POST /admin/system/rollback` 接口，
  权限目录与配置注释同步收敛
- Trae 账号编辑补齐模型限制：白名单 / 映射区可用，模型清单来自上游目录，
  保存 `model_mapping` 时按最新目录刷新 `model_dev_names` 与 `model_functions`
- Release 说明改为按 Conventional Commits 自动归类生成（CHANGELOG 条目缺失时
  不再输出占位句），仓库版本标签发布即带可读更新日志

## v1.2.43

移除腾讯 Marvis 平台接入，只保留 WorkBuddy（国内 / 国际）与 Trae（国内 / 国际）
四个渠道。

- 删除后端 15 个 Marvis 专属文件（OAuth handler、回调 handler、网关协议、
  设备指纹、令牌刷新、钱包与额度同步、模型目录、签到等）与迁移 `261_marvis_platform.sql`
- 删除前端 3 个 Marvis 专属文件（`api/admin/marvis.ts`、`MarvisAuthSteps.vue`、
  `useMarvisOAuth.ts`）
- 平台注册表、wire 装配、路由注册、调度 / 计费 / 指纹 / 白名单等分支中
  的 Marvis 逻辑一并去掉；`check:i18n` 的 zh / en 词条成对删除
- 平台约束迁移 `266_trae_platforms.sql` 的允许集合去掉 `marvis`

## v1.2.26

新增新手礼包领取（对照 AutoBuddy 实测实现）。

`/billing/meter/claim-compensation` 上游已下线，但
`POST https://www.codebuddy.cn/billing/meter/claim-gift` 仍可用，每账号一次。
作为 `activity_gift` 并入互动任务列表（仅国内版），「已领取」识别为终态。

## v1.2.25

修复积分趋势图的获得积分。

`workbuddy_credit_history` 在重构后已无写入方（`AddDailyCredits` 无调用点），
`earned` 永远为 0。改为以 `workbuddy_task_runs` 为获得积分的权威来源，
仅在当天没有历史汇总值时回填，避免重复累加；单账号回退路径同步处理。

## v1.2.24

新增 HTTP 请求指标，清理 WorkBuddy 死代码。

- `internal/metrics` 中间件按「方法 + 状态段」计数，避免路径高基数；
  `/metrics` 输出 `auto2api_http_requests_total` 与请求耗时 summary
- 删除已无引用的 `workBuddyFingerprintPool` / `workBuddyFingerprintAllocateProfile`
  （画像实际由维度派生）

## v1.2.23

指纹展示维度跟随账号自身系统族。

此前 Trae / Marvis 的指纹弹窗按随机系统族派生主机名、字体、WebGL，
会出现 Windows 机器显示 `MacBook-Pro`、macOS 出现 Microsoft YaHei 的矛盾。
现在按账号 OS 传入 family，并修正兜底表中 Apple M4 Pro 的 GPU 与 CPU 型号不一致。
新增 `ValidateDimensionExtras` 及对应测试。

## v1.2.22

上游错误统一归类并计入指标。

新增 `internal/errcode`：按状态码与响应体归类为 `auth_expired` / `risk_blocked` /
`rate_limited` / `bad_request` / `upstream_error`，风控（4100404）优先于鉴权判断。
在 OpenAI 兼容网关的上游错误处理处统一计数，通过 `/metrics` 暴露
`auto2api_upstream_errors_total{platform,class}`。不改变请求行为。

## v1.2.21

新增真实 `/metrics` 端点。

此前 `/metrics` 命中的是前端 catch-all，返回 index.html，并不存在指标。
现在输出 uptime、goroutine、堆内存、GC 次数，Prometheus 文本格式、无第三方依赖；
同时在 embed 中间件的放行列表加入 `/metrics`，避免被 SPA 接管。

## v1.2.20

删除 service 包无法编译的历史测试文件（537 个），构建流程新增 service 包测试编译检查。

这些测试引用了仓库里已不存在的符号（`AccountTypeBedrock`、`anthropicHTTPUpstreamRecorder`、
`domain.PlatformGemini` 等），并存在 `floatPtr` 重复声明，导致整包测试无法编译。
删除后包恢复可测；需要时可按文件从 git 历史恢复。

## v1.2.19

新增硬件画像自洽性校验：`ValidateFingerprintRealism` / `FingerprintMacSpecIssue`，
由独立包 `internal/fingerprintrealism` 在 CI 中执行，不依赖 service 包的历史测试。

## v1.2.18

硬件画像改为国内环境并保证机型自洽：

- 时区/语言收敛为 `Asia/Shanghai` + `zh-CN`
- 字体集按系统拆分，macOS 不再出现 Microsoft YaHei，Windows 不再出现 PingFang SC
- WebGL 由芯片/显卡推导，M2 Pro 不会再报 Apple M4
- 主机名跟随系统，macOS 不再出现 `DESKTOP-XXXXXXX`
- macOS 屏幕/容量按真实内置面板收敛，移除 Studio Display 分辨率
- Marvis 画像修正：M2 Pro 18GB→16GB、i5-10400 8→6 核、i3-9100 6→4 核、7745HX 14→8 核

## v1.2.17

交付链修正：

- 修复镜像构建读取版本号路径错误（`VERSION` 构建参数此前为空）
- `latest` 标签策略调整
- Deploy 工作流从「推送二进制 + systemd」改为发布产物校验，与容器化部署一致

## v1.0.6

修复积分卡片不自动更新。

`CreditsOverviewCards` 只在挂载时读一次快照，之后不再刷新。后端快照其实已是
最新（四个 Marvis 账号合计 4000 万），但卡片仍显示首次加载的数字，账号恢复
后总额看起来少了 1000 万。

改为接入 `useAutoRefresh`——与频道状态页、账号列表同一套机制：
30 / 60 / 300 秒可选、默认开启、页面不可见时暂停。
`useAutoRefresh` 只管理状态，定时器需显式调用 `start()`——漏掉这一步等于没刷新。组件同时暴露 `refresh()`，
带 `sync=1` 让后端立刻重读上游后再返回。

## v1.0.5

Marvis 账号加入自动续期；授权第一步不再锁死。

**自动续期**

Marvis 的 access token 来自上游 Cookie，微信登录只有 2 小时寿命。一旦过期，
所有调用返回 401 4100403「登录态过期」，额度接口取不到 `data` 字段，账号被
判零额度并自动停用。上游有续期端点，此前只有手动刷新接口在调用。

额度同步现在会在 token 距过期 30 分钟以内先续期再读额度。续期按账号串行：
上游成对轮换 access/refresh，并发续期会让后到的请求把 refresh_token 打成
废值。续期结果整组写回原凭据。

**授权流程**

生成链接后第一步（渠道选择）不再禁用。选错渠道时可直接改选，切换会清空
链接与回调输入，第二步重新开始。仅在请求进行中锁定，避免连点。

重新授权弹窗关闭时现在也会重置 Marvis 状态——此前只重置 WorkBuddy，
导致关掉再打开仍显示上一个已过期的链接。

## v1.0.4

修复仪表盘 Marvis 总积分不随账号增加而更新。

两个服务在刷新 Marvis 额度：`MarvisWalletSync` 把单账号钱包写进
`account.extra`，`MarvisCreditSync` 跨账号求和生成看板快照。后者构造了
却没有启动——没有任何地方调用 `Start()`。

结果是看板显示的是首次按需查询时的账号数：新加账号后 `account.extra`
已更新，快照却停在旧值，四个账号各 1000 万只报出 1000 万。

现已把 `MarvisCreditSync` 接入 Application 并在钱包同步旁一并启动。
两个查询都是全量列账号、不按归属过滤，因此总额覆盖所有用户添加的账号。

## v1.0.3

清理前端对不存在接口的调用，并修正构建流程。

- 管理登录时会请求 `/admin/compliance`，该接口在后端已不存在，每次返回 401。
  合规确认对话框因此永远不会弹出。已移除整个链路：store、API 客户端、
  对话框组件、语言文案与对应拦截器测试。
- 设置加载时会请求 `/admin/payment/config`，同样不存在。支付开关改读
  系统设置里的 `payment_enabled` 字段，该字段后端有返回。
- 删除 `getConfig` 客户端方法，已无调用方。

构建：

- 打标签与推 main 曾各触发一次完整构建，同一版本产生两份产物。改为只由
  标签驱动，PR 仅做编译校验，一次发布只构建一次。
- 升级 `pnpm/action-setup` 到 v5、`softprops/action-gh-release` 到 v3，
  这两个是最后仍运行在 Node 20 上的 action。

## v1.0.2

修复 v1.0.1 未覆盖的积分精度问题。

上一版只改了仪表盘的两张卡片，其余位置的积分仍按四位小数或按量级切换精度
显示，同一屏幕上会出现 `8,475.74` 与 `0.0004` 并存。现统一为两位小数，
共 20 处：模型成本表、用量统计卡、账号统计弹窗、积分明细弹窗、用量趋势图、
模型与端点分布图、平台用量拆分、API Key 列表。

千位以上保留 K 单位，形如 `1,234.57K`。风控阈值仍为四位小数——那是百分比，
不是积分。

## v1.0.1

修复版，解决上一版遗留的三处界面细节。

- 版本号显示重复前缀，页头渲染成 `vv1.0.0`。后端返回值本身带 `v`，
  徽章又补了一次前缀；现在只在缺失时补。（`v1.0.0` 起所有构建均受影响）
- 仪表盘积分精度不统一。管理端按量级切换 2 / 3 / 4 位小数，用户端固定
  4 位，同一排卡片里数字精度各异；现统一为两位小数。
- 积分卡片图标重复。第四张「平台合计」与第二张「WorkBuddy 总量」共用
  trophy，改为 grid，四张卡片图标互不相同。

界面调整：

- 第三行第三、四张卡片（Marvis 与合计）改用 K 单位显示，
  形如 `1,234.57K`，仍保留两位小数。

构建：

- 升级 GitHub Actions 到 Node 24 运行时（checkout v5、setup-go v6、
  setup-node v5、artifact v5）。此前的 Node 20 弃用提示来自 action
  自身，与工具链无关。
- 停用 Docker 镜像构建，日常 CI 不再产出镜像。需要镜像时用仓库内的
  Dockerfile 自行构建。

## v1.0.0

首个正式版本。WorkBuddy（国内版 / 国际版）与腾讯 Marvis 双平台
OpenAI 兼容网关。

平台：

- 三个渠道各自独立的 OAuth 授权：WorkBuddy 走浏览器授权，Marvis 支持
  QQ 与微信扫码，完成后粘贴回调地址换取登录态。
- WorkBuddy 国际站走 console 两段式会话，先建会话拿 conversationId
  再发起对话。
- 模型清单从上游 `/v3/config` 动态拉取。

计费：

- 结算单位是积分。
- 模型价格从上游 `credits` 倍率实时读取，不落库，避免维护会过期的副本；
  取不到时回落到通用价格库。
- 积分归零的账号自动停止调度。

账号管理：

- 所有登录用户对全部账号拥有完整操作权限，编辑与删除按钮仅管理员可见。
- 授权流程三步：选渠道 → 生成链接 → 粘贴回调地址，按钮状态随流程推进。
- 支持测试连接、查看统计、硬件指纹与重新授权。

部署：

- 单个二进制内嵌前端产物，无外部静态文件依赖。
- 需要 PostgreSQL 与 Redis。

---

## v1.0.23

验证在线升级链路的版本。无功能变更。


## v1.0.24

修复在线升级：下载文件与解包目标同名导致二进制被写成 0 字节。解包格式改为按内容嗅探。


## v1.0.25

在线升级端到端验证版本。无功能变更。


## v1.0.26

在线升级下载加入重试，缓解 release-assets 偶发连接超时。


## v1.0.27

在线升级最终验证版本。


## v1.0.28

修复在线升级的校验文件名匹配。


## v1.0.29

在线升级端到端验证。


## v1.0.35

- 升级面板改用环形进度
- 支持自动下载与自动安装开关
- 更新日志可滚动查看


## v1.0.37

- 升级面板：环形进度、自动下载、自动安装
- 更新日志可滚动
- 修复部分账号积分显示不可用


## v1.0.42

- 弹窗居中
- 开关位置修复


## v1.0.44

- 弹窗尺寸统一
- 内容超出时滚动
- 位置恢复初始

