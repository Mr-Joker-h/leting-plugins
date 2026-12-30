# Leting Notify Plugin（`com.leting.notify`）

乐听（LeTing）通知推送插件：订阅宿主 `notification.created` 事件，把站内通知中心的新通知推送到外部渠道。

- 插件 ID：`com.leting.notify`
- 二进制名：`leting-plugin-notify`
- 版本：`1.0.0`（`apiVersion: 1`，`minHostVersion: 0.19.0`）
- 能力：`capabilities: ["notify"]`、`provides: ["notify.channels"]`
- 订阅事件：`notification.created`
- 权限：`config.own`、`ui.serve`（不访问宿主数据库或实体接口）
- 仓库：<https://github.com/Mr-Joker-h/leting-plugins/tree/main/plugins/notify>

当前版本实现 **Telegram Bot** 渠道；配置结构与渠道注册表已为 QQ、微信、VoceChat、飞书、企业微信、钉钉、Bark、Server酱和通用 Webhook 预留，后续版本按需增加对应字段与发送实现。

> 设计原则：插件只保留自身运行必需的配置；消息接收人、通知类型过滤、站点访问地址等跨插件通用设置统一放在宿主通知中心的「通知设置」（小齿轮图标）中，由宿主在派发 `notification.created` 事件前完成过滤。

## 功能

| 功能 | 入口 | 说明 |
|---|---|---|
| 宿主统一通知设置 | 宿主通知中心面板的配置小图标（管理员可见） | 设置消息接收人（全部通知/仅通知人/仅管理员）、通知类型过滤与站点访问地址；对所有通知推送插件统一生效 |
| 通知推送设置 | 宿主 `admin.settings.tab`（id `config`，schema `config`） | 仅插件必需项：总开关、通知渠道、超时、代理，以及 Telegram Bot Token、对象/群组 ID、API 地址、消息格式、话题 ID、静默发送、禁用链接预览 |
| 推送记录 / 测试 | 宿主 `admin.settings.tab`（id `status`，iframe `web/status/index.html`） | 查看脱敏配置摘要、最近推送日志，发送测试消息 |
| 事件联动 | `POST /v1/events` | 接收宿主在写入站内通知后派发的 `notification.created` 事件 |
| 跨插件 RPC | `POST /v1/rpc` | `notify.channels.list` 返回渠道注册表 |

## 与宿主通知中心联动

宿主在 `CreateNotification` / `NotifyUserOrAdmins` 写入 `notifications` 表后派发 `notification.created`：

```json
{
  "eventId": "…",
  "event": "notification.created",
  "occurredAt": "2026-12-30T00:00:00Z",
  "payload": {
    "notificationId": 12,
    "notificationIds": [12],
    "kind": "library_scan",
    "title": "有声书库扫描完成",
    "content": "「书库」扫描完成：新增 2 本…",
    "link": "/libraries/1",
    "createdAt": "2026-12-30T15:04:05.000Z",
    "audience": "admin",
    "requestedBy": 0,
    "recipient": null,
    "recipients": [{"id": 1, "username": "admin", "displayName": "管理员", "role": "admin"}],
    "siteUrl": "https://leting.example.com"
  }
}
```

- `audience: "user"`：通知发起人（`recipient` 为具体用户；系统可读取其用户 ID、用户名、显示名、角色）。
- `audience: "admin"`：系统/管理通知，发送给全部启用中的管理员（`recipients` 为管理员列表；插件只推送一次，避免管理员数量导致重复刷屏）。
- 宿主已在派发前按「通知设置」完成消息接收人与通知类型过滤，并在事件中附带 `siteUrl`（来源：宿主通知中心统一设置，例如 `https://leting.example.com`）；插件直接使用事件中的 `siteUrl` 补全站内链接，不再重复定义通用字段。
- 插件对 `eventId` 做持久化幂等去重；相同事件重投返回 `duplicate: true`。
- 事件到达后先按插件自身配置过滤（总开关、渠道与凭据），命中后立即返回 2xx 并异步发送，失败按 1s / 5s / 30s 退避重试（429 遵守 `retry_after`，最长 60s），最终结果写入推送日志。

## 配置字段（`configSchema`）

插件只有自身必需的渠道配置；通用路由设置由宿主通知中心维护：

| 宿主统一设置 | 说明 |
|---|---|
| 消息接收人（`recipientScope`） | `all` 全部通知 / `user` 仅通知人 / `admin` 仅管理员 |
| 通知类型过滤（`notifyKinds`） | 逗号分隔，如 `library_scan,novel_cleanup`；留空为全部 |
| 站点访问地址（`siteUrl`） | 用于把站内链接转为完整可点击链接，通过事件 `siteUrl` 下发 |

### 插件自身通用字段

| 字段 | 类型 | 默认 | 说明 |
|---|---|---|---|
| `enabled` | boolean | `true` | 插件推送总开关 |
| `channel` | enum | `telegram` | 通知渠道：`telegram` 已实现；`qq`、`wechat`、`vocechat`、`feishu`、`wecom`、`dingtalk`、`bark`、`serverchan`、`webhook` 已预留，当前选择会在保存时提示暂未实现 |
| `timeoutSeconds` | integer | `10` | 单次推送请求超时 1–60 秒 |
| `proxy` | string | 空 | 出站代理，支持 `http://` / `https://`；未填写时跟随环境变量 |

### Telegram 字段（当前实现）

| 字段 | 类型 | 说明 |
|---|---|---|
| `telegramBotToken` | secret | `@BotFather` 获取的 Bot Token；GET `/v1/config` 仅返回 `{set,last4}`，日志与错误中脱敏 |
| `telegramChatId` | string | 通知对象 ID（私聊用户数字 ID，如 `123456789`）或群组/频道 ID（如 `-1001234567890`、`@channelusername`） |
| `telegramApiBase` | string | 默认 `https://api.telegram.org`，支持自建 Bot API（仅 http/https，禁止内嵌用户名密码） |
| `telegramParseMode` | enum | `HTML`（默认，标题加粗并转义正文）或 `plain` 纯文本 |
| `telegramMessageThreadId` | integer | 超级群组话题（Topics）ID，0 表示不指定 |
| `telegramDisableNotification` | boolean | 静默发送（不响铃/震动） |
| `telegramDisableWebPagePreview` | boolean | 禁用链接预览（默认开启） |

发送使用 Telegram Bot API `POST {apiBase}/bot{token}/sendMessage`，文本按 4096 字符上限安全截断；仅 http/https 出站，限制响应体读取大小，错误信息会替换 Token 明文。

### 预留渠道字段规划

新增渠道时复用插件自身通用字段，并实现 `notify.Channel` 接口（`ID()` / `Send(ctx, cfg, msg)`），按下表补充渠道凭据与目标字段；消息接收人、类型过滤、站点地址继续复用宿主通知中心的统一设置：

| 渠道 | 规划字段（示例） | 发送适配 |
|---|---|---|
| QQ | `qqAppId`、`qqAppSecret` / `qqBotToken`、`qqTargetType`（user/group/channel）、`qqTargetId`、`qqSandbox`、`qqApiBase` | QQ 官方机器人 API / OneBot 兼容 WebSocket 或 HTTP |
| 微信 | `wechatAppId`、`wechatAppSecret`、`wechatTemplateId`、`wechatOpenId`、`wechatApiBase` | 微信公众号模板消息（个人微信无官方推送 API） |
| VoceChat | `vocechatBaseUrl`、`vocechatApiKey`、`vocechatTargetId`、`vocechatTargetType`（user/group/channel） | VoceChat Bot API |
| 飞书 | `feishuWebhookUrl`、`feishuSecret`；或 `feishuAppId`、`feishuAppSecret`、`feishuChatId` | 群机器人 Webhook（签名校验）或开放平台应用消息 |
| 企业微信 | `wecomWebhookUrl`；或 `wecomCorpId`、`wecomAgentId`、`wecomSecret`、`wecomToUser` / `wecomToParty` | 群机器人 Webhook 或应用消息 |
| 钉钉 | `dingtalkWebhookUrl`、`dingtalkSecret`、`dingtalkAtMobiles`、`dingtalkAtUserIds` | 自定义机器人 Webhook（加签） |
| Bark | `barkServerUrl`、`barkDeviceKey`、`barkGroup`、`barkSound` | Bark 官方 / 自建服务 API |
| Server酱 | `serverChanSendKey`、`serverChanEndpoint` | Server酱 Turbo / Server酱³ |
| 通用 Webhook | `webhookUrl`、`webhookMethod`、`webhookHeaders`、`webhookSecret`、`webhookTemplate` | 自定义 JSON 模板与 HMAC 签名 |

## HTTP 端点

### 宿主控制端点（需 `Authorization: Bearer <LETING_PLUGIN_TOKEN>`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/health` | 健康检查 |
| GET | `/v1/manifest` | 返回内嵌 `manifest.json` |
| GET | `/v1/config` | 生效配置视图；`telegramBotToken` 仅返回 `{set,last4}` |
| PUT | `/v1/config` | 接收宿主推送的完整/部分配置；校验失败返回 422 `{code:"validation_failed",error,fields}` |
| POST | `/v1/events` | 接收 `notification.created` 事件；立即确认并异步投递 |
| POST | `/v1/migrate` | 返回 `{ok:true,imported:{}}`（兼容协议） |
| POST | `/v1/rpc` | `notify.channels.list` |
| POST | `/v1/shutdown` | 优雅退出 |

### 代理业务路由（`/api/plugins/com.leting.notify/proxy/*`）

均要求管理员上下文（宿主注入 `X-Leting-User-Perms`）：

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/plugin/notify/status?limit=100` | 脱敏配置摘要、渠道列表与最近推送日志 |
| GET | `/plugin/notify/logs?limit=100` | 最近推送日志 |
| POST | `/plugin/notify/test` | 使用已保存配置同步发送测试消息（body 可选 `{title,content}`） |

宿主统一通知设置由宿主提供：`GET /api/notifications/settings`、`PUT /api/notifications/settings`（仅管理员，设置项：`recipientScope`、`notifyKinds`、`siteUrl`）。

## 数据与日志

数据目录（`LETING_DATA_DIR`，权限 0700）：

- `state.json`（0600，原子写）：当前配置（含 Token，仅本机可见）、最近 2000 条已处理 `eventId`、最近 300 条投递日志与自增日志 ID。
- 日志只记录事件类型、标题、对象类型、渠道、状态、次数与脱敏错误，不记录 Token；配置 GET/状态页不返回 Token 明文。

## 本地开发与验证

要求 Go 1.27（仅标准库）：

```powershell
cd F:\leting-plugins\plugins\notify
go test ./...
go vet ./...
```

打包（在私有插件库根目录）：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\package.ps1 -Plugin notify -UpdateMarket
```

发布 tag：`notify-v1.0.0`（需先在 `leting-market.json` 中登记插件条目）。

## 安全说明

- 仅监听回环地址；入站接口常量时间校验插件 Token。
- Token 仅保存在宿主插件设置与插件 `state.json`（0600）；错误/日志脱敏，不会写入外部日志。
- 仅允许 http/https 渠道地址；禁止内嵌用户名密码（代理除外）；响应体有大小限制。
- 当前实现对跳转后的请求地址不做私网限制（Telegram API 地址由管理员自行配置）；请只配置可信的 API 基址与代理。
- 事件入队后异步投递；插件进程退出时未完成的队列项会被丢弃（宿主内存事件总线同样不持久化，重启期间可能漏发通知）。
