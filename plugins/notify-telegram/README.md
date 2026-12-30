# Leting Telegram 推送插件（`com.leting.notify.telegram`）

乐听（LeTing）通知体系中的 **Telegram 专用推送插件**：一个插件只负责一个通知渠道。其他渠道（飞书、企业微信、钉钉、QQ、微信、VoceChat、Bark、Server酱等）由其他通知插件各自实现；管理员在宿主通知中心的「通知设置」中从已安装插件里勾选启用哪些通知渠道。

- 插件 ID：`com.leting.notify.telegram`
- 二进制名：`leting-plugin-notify-telegram`
- 版本：`1.0.0`（`apiVersion: 1`，`minHostVersion: 0.20.0`）
- 能力：`capabilities: ["notify"]`
- 渠道声明：`provides: ["notify.channel.telegram"]`
- 订阅事件：`notification.created`
- 权限：`config.own`、`ui.serve`
- 仓库：<https://github.com/Mr-Joker-h/leting-plugins/tree/main/plugins/notify-telegram>

## 设计原则

- 插件只放自身必需配置：Telegram Bot Token、通知对象/群组 ID、API 地址、消息格式、话题 ID、静默发送、禁用链接预览、代理、超时与插件开关。
- 跨渠道通用设置统一在宿主通知中心配置，不在插件中重复定义：
  - 消息接收人（全部通知 / 仅通知人 / 仅管理员）
  - 通知类型过滤
  - 站点访问地址
  - **启用的通知渠道**（从已安装的通知插件中勾选）
- 首次安装时插件配置为空也能通过宿主配置推送；未填写 Token 或目标 ID 时事件会记录为“未配置跳过”，测试发送时再明确提示需要填写。

## 功能

| 功能 | 入口 | 说明 |
|---|---|---|
| Telegram 推送设置 | 宿主 `admin.settings.tab`（id `config`，schema `config`） | 仅 Telegram 必需项 |
| 推送记录 / 测试 | 宿主 `admin.settings.tab`（id `status`，iframe `web/status/index.html`） | 配置摘要、最近推送日志与测试发送 |
| 通知联动 | `POST /v1/events` | 接收宿主派发的 `notification.created` 事件 |
| 状态 RPC | `POST /v1/rpc` | `notify.telegram.status` |

## 宿主统一设置与渠道选择

宿主在通知中心面板提供小齿轮「通知设置」，维护 `GET/PUT /api/notifications/settings`（仅管理员）：

- `recipientScope`：`all` / `user` / `admin`
- `notifyKinds`：逗号分隔通知类型过滤，留空为全部
- `siteUrl`：站点访问地址，用于补全站内链接
- `channels`：启用的通知插件 ID 列表；宿主在派发 `notification.created` 前按此列表定向发送

宿主还通过 `GET /api/notifications/channels` 返回当前已安装/启用且声明 `capabilities: ["notify"]` 的插件渠道列表，供通知中心勾选。通知插件需在 `provides` 中声明 `notify.channel.<id>`（本插件为 `notify.channel.telegram`）。

## 配置字段（`configSchema`）

| 字段 | 类型 | 默认 | 说明 |
|---|---|---|---|
| `enabled` | boolean | `true` | Telegram 推送开关 |
| `telegramBotToken` | secret | 空 | `@BotFather` 获取的 Bot Token；不回显明文，日志/错误脱敏 |
| `telegramChatId` | string | 空 | 通知对象 ID（私聊用户数字 ID）或群组/频道 ID（如 `-100...`、`@channelusername`） |
| `telegramApiBase` | string | `https://api.telegram.org` | 自建 Bot API 可修改，仅 http/https |
| `telegramParseMode` | enum | `HTML` | `HTML` 或 `plain` 纯文本 |
| `telegramMessageThreadId` | integer | `0` | 超级群组话题 ID，0 不指定 |
| `telegramDisableNotification` | boolean | `false` | 静默发送 |
| `telegramDisableWebPagePreview` | boolean | `true` | 禁用链接预览 |
| `proxy` | string | 空 | 出站代理，支持 `http://` / `https://` |
| `timeoutSeconds` | integer | `10` | 请求超时 1–60 秒 |

发送使用 Telegram Bot API `POST {apiBase}/bot{token}/sendMessage`，文本按 4096 字符上限安全截断；仅 http/https 出站，限制响应体大小，错误信息替换 Token 明文。

## HTTP 端点

### 宿主控制端点（需 `Authorization: Bearer <LETING_PLUGIN_TOKEN>`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/health` | 健康检查 |
| GET | `/v1/manifest` | 返回内嵌 `manifest.json` |
| GET | `/v1/config` | 配置视图；`telegramBotToken` 仅返回 `{set,last4}` |
| PUT | `/v1/config` | 接收宿主完整/部分配置；语法格式错误返回 422 |
| POST | `/v1/events` | 接收 `notification.created`；立即确认并异步投递 |
| POST | `/v1/migrate` | 返回 `{ok:true,imported:{}}` |
| POST | `/v1/rpc` | `notify.telegram.status` |
| POST | `/v1/shutdown` | 优雅退出 |

### 代理业务路由（`/api/plugins/com.leting.notify.telegram/proxy/*`）

均要求管理员上下文（宿主注入 `X-Leting-User-Perms`）：

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/plugin/notify/status?limit=100` | 脱敏配置摘要与最近推送日志 |
| GET | `/plugin/notify/logs?limit=100` | 最近推送日志 |
| POST | `/plugin/notify/test` | 使用已保存配置同步发送测试消息（body 可选 `{title,content}`，缺少凭据返回 422 字段错误） |

## 数据与日志

数据目录（`LETING_DATA_DIR`，权限 0700）：

- `state.json`（0600，原子写）：当前配置（含 Token，仅本机可见）、最近 2000 条已处理 `eventId`、最近 300 条投递日志。
- 日志只记录类型、标题、对象类型、渠道、状态、次数与脱敏错误，不记录 Token。

## 本地开发与验证

要求 Go 1.27（仅标准库）：

```powershell
cd F:\leting-plugins\plugins\notify-telegram
go test ./...
go vet ./...
```

在公开插件库根目录校验与打包：

```powershell
python scripts/validate.py --market leting-market.json --plugins-dir plugins --repo Mr-Joker-h/leting-plugins
powershell -ExecutionPolicy Bypass -File scripts/package.ps1 -Plugin notify-telegram
```

发布 tag：`notify-telegram-v1.0.0`。

## 安全说明

- 仅监听回环地址；入站接口常量时间校验插件 Token。
- Token 仅保存在宿主插件设置与插件 `state.json`（0600），错误/日志脱敏。
- 仅允许 http/https 渠道地址与代理，限制响应体读取大小。
- 当前实现未对重定向后的目标做私网限制（Telegram API 地址由管理员自行配置）；请只配置可信 API 基址与代理。
- 事件入队后异步投递；插件进程退出时未完成的队列项会丢弃。
