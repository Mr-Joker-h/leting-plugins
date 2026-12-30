# 乐听插件开发指南（契约版）

本文是乐听（LeTing）插件开发的**权威契约**，说明第三方开发者如何为乐听开发可独立发布、可被插件市场安装的插件。所有插件（包括官方私有插件库与公开插件库）必须严格遵守本文及 `contract/v1/` 中的机器可读契约。

本文重点覆盖两类官方能力插件：

- **刮削插件**（`capabilities: ["scraper"]`）：提供数据源、候选搜索、平台凭据、自动刮削、Cookie 保活等。
- **AI 插件**（`capabilities: ["ai"]`）：提供 AI 配置、分类建议、人物分析、候选排序与用量统计。
- **通知插件**（`capabilities: ["notify"]`，单渠道）：每个插件只实现一个推送渠道并声明 `provides: ["notify.channel.<渠道标识>"]`（例如 `com.leting.notify.telegram` 提供 `notify.channel.telegram`），订阅 `notification.created` 事件。插件只配置自身必需字段；消息接收人、通知类型过滤、站点地址以及启用哪些通知渠道由宿主通知中心统一设置（从已安装的通知插件中勾选）。其他渠道由其他独立通知插件实现。

配套资源：

- Go SDK：`sdk/go`（模块路径 `github.com/Mr-Joker-h/leting-plugins/sdk/go`）
- 最小插件模板：`templates/plugin`
- 机器可读契约：`contract/v1/manifest.schema.json`、`contract/v1/market-index.schema.json`
- 本地/CI 校验脚本：`scripts/validate.py`
- 公开插件仓库：`https://github.com/Mr-Joker-h/leting-plugins`
- 私有插件仓库（个人使用）：`https://github.com/Mr-Joker-h/leting-plugins-private`

> 宿主运行环境：Go 1.27、PostgreSQL 17、单二进制内嵌 React 前端；插件与宿主的协议版本为 `apiVersion: 1`，宿主最低版本字段为 `minHostVersion`（当前插件使用 `0.1.1`）。

---

## 1. 总体架构与信任模型

- 每个插件是一个**独立 Go 二进制进程**，由宿主按需启动、健康检查、崩溃重启与停止。
- 插件只监听 `127.0.0.1` 随机端口，宿主与插件之间通过本机 HTTP/JSON 通信（回环端口 + 每进程随机 Token）。
- 插件不直接连接宿主数据库；所有数据读写必须通过**宿主内部 API（Bridge）**完成，由宿主校验权限、字段与资源级访问控制。
- **插件市场默认内置 0 个来源**。管理员在后台手动添加 GitHub 仓库作为市场源，并用配置的 GitHub Token 拉取私有/公开仓库。
- 安装插件等同于管理员授权在本机运行第三方代码，没有操作系统级沙箱；请只从可信来源安装插件。
- 插件进程可通过 `GET /internal/host/v1/...` 访问宿主能力，权限由其 `manifest.json` 中 `permissions` 声明并由宿主逐端点校验。

### 1.1 单仓多插件推荐结构（必须）

乐听插件市场采用“一个 Git 仓库 = 一个市场源，仓库根目录 `leting-market.json` 列出多个插件”的模式。不要在单个插件目录内再放独立市场索引或独立发布工作流。

```text
leting-plugins/                      # 市场源仓库根目录（公开库或私有库）
├─ leting-market.json                # 唯一市场索引（根目录，plugins 数组可含多个插件）
├─ plugins/
│  └─ <slug>/                        # 一个插件一个目录，slug 小写（如 scraper / ai）
│     ├─ cmd/leting-plugin-xxx/main.go   # 进程入口：--listen、握手、HTTP 服务、stdin EOF 退出
│     ├─ internal/...                # 业务实现
│     ├─ pluginapi/                  # 可选：协议结构体/常量；推荐改用/复用 sdk/go
│     ├─ web/                        # 可选：插件 iframe 前端静态资源（原生 HTML/CSS/JS）
│     ├─ manifest.json               # 插件清单（必需）
│     ├─ LICENSE
│     └─ README.md
├─ scripts/
│  ├─ package.ps1                    # 本地三平台打包（可选更新索引）
│  ├─ update_market.py               # 发布后按真实 size/sha256 回填索引
│  └─ validate.py                    # 清单/索引/资产契约校验
├─ contract/v1/                      # JSON Schema 契约
├─ sdk/go/                           # 公共 Go SDK（独立 go.mod）
├─ templates/plugin/                 # 第三方起步模板
└─ .github/workflows/
   ├─ release.yml                    # tag `<slug>-v<version>` 触发构建、Release、索引回填
   └─ contract.yml                   # 契约校验 CI
```

宿主只读取每个市场源根目录的 `leting-market.json`，不会扫描插件目录，因此索引与插件目录、发布资产必须保持一致。

---

## 2. 插件清单 `manifest.json`

打包时放在安装包根目录；运行时也应可从插件 `GET /v1/manifest` 返回。宿主严格校验字段（未知顶层字段需以 `x-` 开头）。

### 2.1 字段说明

| 字段 | 必填 | 说明 |
|---|---|---|
| `schemaVersion` | 是 | 固定 `1` |
| `id` | 是 | 插件唯一 ID，正则 `^[a-z0-9][a-z0-9._-]{2,63}$`（示例：`com.leting.scraper`、`com.leting.ai`） |
| `name` | 是 | 显示名称，≤100 字符 |
| `version` | 是 | 语义化版本，格式 `x.y.z`，必须与 release tag 去掉 `v` 一致（如 `v1.0.2` ↔ `1.0.2`） |
| `apiVersion` | 是 | 协议版本，固定 `1` |
| `description` | 否 | 描述（≤4000 字符），用于市场展示 |
| `author` | 否 | 作者（≤120 字符） |
| `homepage` | 否 | HTTP(S) 主页 URL |
| `license` | 否 | 许可证名称（≤120 字符） |
| `minHostVersion` | 否 | 最低宿主版本（`x.y.z`，宿主 `dev` 版本会跳过检查） |
| `binaryName` | 是 | 二进制文件名，正则 `^[A-Za-z0-9._-]{1,64}$`，不能包含路径分隔符 |
| `capabilities` | 否 | 能力枚举：`scraper`、`ai`、`notify` |
| `provides` | 否 | 对外提供的能力契约名，例如 `ai.assist`、`scraper.metadata`、`scraper.autoscrape` |
| `consumes` | 否 | 依赖/可选消费的能力契约名，例如刮削插件可声明 `ai.assist` 作为可选增强 |
| `events.subscribe` | 否 | 订阅的宿主事件名列表（目前有 `book.ingested`、`novel.ingested`、`notification.created`） |
| `permissions` | 是 | 宿主内部 API 权限白名单，见下表 |
| `configSchema` | 否 | 插件设置 JSON Schema（宿主原样渲染为设置表单） |
| `ui.slots` | 否 | 前端槽位声明（`schema` 或 `iframe`） |
| `ui.pages` | 否 | 插件静态页面声明（入口相对 `web/`） |
| `ui.schemas` | 否 | 命名 schema 集合，slot 的 `schema` 可引用其 key 或 `"config"` |

允许的权限值（未知权限会导致清单校验失败）：

- `books.read` / `books.write`
- `novels.read` / `novels.write`
- `authors.read` / `authors.write`
- `narrators.read` / `narrators.write`
- `covers.write`（书籍/小说封面、作者/演播者头像上传）
- `classifications.read`（分类词表读取与校验）
- `config.own`（插件读取/回写自己的设置；`PATCH /internal/host/v1/settings/self` 必需）
- `ui.serve`（**提供任何 iframe/静态页面时必需**，缺失会导致静态页 404）

### 2.2 示例（最小刮削插件）

```json
{
  "schemaVersion": 1,
  "id": "com.example.scraper",
  "name": "示例刮削插件",
  "version": "1.0.0",
  "apiVersion": 1,
  "description": "提供示例平台的书/小说/人物元数据搜索",
  "author": "example",
  "homepage": "https://github.com/example/leting-plugin-example",
  "license": "MIT",
  "minHostVersion": "0.1.1",
  "binaryName": "leting-plugin-example",
  "capabilities": ["scraper"],
  "provides": ["scraper.metadata", "scraper.autoscrape"],
  "consumes": ["ai.assist"],
  "events": { "subscribe": ["book.ingested", "novel.ingested"] },
  "permissions": [
    "books.read", "books.write",
    "novels.read", "novels.write",
    "authors.read", "authors.write",
    "narrators.read", "narrators.write",
    "covers.write", "classifications.read",
    "config.own", "ui.serve"
  ],
  "configSchema": {
    "type": "object",
    "properties": {
      "apiKey": {
        "type": "string",
        "title": "平台 API Key",
        "format": "secret",
        "maxLength": 4000
      }
    }
  },
  "ui": {
    "slots": [
      {
        "slot": "admin.settings.tab",
        "id": "credentials",
        "title": "平台凭据",
        "type": "schema",
        "schema": "config",
        "order": 20,
        "authz": "admin"
      },
      {
        "slot": "admin.settings.tab",
        "id": "autoscrape",
        "title": "自动刮削",
        "type": "iframe",
        "page": "autoscrape/index.html",
        "order": 21,
        "authz": "admin"
      }
    ],
    "pages": [
      { "id": "autoscrape", "title": "自动刮削", "entry": "web/autoscrape/index.html" }
    ]
  }
}
```

### 2.3 槽位（UI Slots）

槽位字段：`slot, id, title, type("schema"|"iframe"), schema?, page?, description?, order, authz`。`authz` 枚举：`admin`、`bookEditor`、`contentEditor`、`authenticated`。

已支持的槽位名（未知槽位会被忽略并告警）：

| 槽位 | 宿主位置 | 典型用途 |
|---|---|---|
| `admin.settings.tab` | 管理员「插件 → 设置」标签页 | 刮削：平台凭据(schema) / 自动刮削(iframe)；AI：AI 助手(schema) / AI 用量(iframe) |
| `book.edit.classification` | 书籍编辑页分类区 | AI 分类建议（`iframe`） |
| `novel.edit.classification` | 小说编辑页分类区 | AI 分类建议（`iframe`） |
| `author.detail.panel` | 作者详情页 | AI 人物分析（`iframe`） |
| `narrator.detail.panel` | 演播者详情页 | AI 人物分析（`iframe`） |

- 手动刮削的实体页面面板由**宿主统一聚合界面**提供，刮削插件**不需要**声明 `book.detail.scrape`、`book.edit.scrape`、`novel.*.scrape` 等槽位；这些槽位即使声明也不会被作为主刮削入口。
- `type: "schema"` 使用 `schema` 引用的 JSON Schema（`"config"` 表示 `configSchema`）；宿主按用户权限过滤槽位，未授权用户看不到对应 UI。
- `type: "iframe"` 的 `page` 必须是 `web/` 下以 `.html` 结尾的相对路径（不能以 `/` 开头、不能含 `..`）。

### 2.4 配置表单 Schema 约定

宿主支持 JSON Schema 子集：`type: object/string/integer/number/boolean`、`required`、`enum`、`minimum/maximum`、`minLength/maxLength`、`pattern`、`default`、`format: "secret"`、`x-widget: textarea|switch|password|select|number`、`x-section`/`x-sections`。

- **默认值**：安装插件时，宿主会把 `configSchema` 中非 secret 字段的 `default` 写入 `plugin_settings` 并推送给插件；提示词等字段应提供合理默认值。
- **secret 字段**：管理员保存时空值保持原值、显式 `null` 清除、新值覆盖；任何管理 GET 只返回 `{set, last4}`，不会返回明文；插件 `GET /v1/config` 也应以“是否已设置/末 4 位”表示 secret。
- **宿主 → 插件配置推送**：宿主通过 `PUT /v1/config`（body `{"values": {...}}`，含 secret 明文，仅本机回环 + 插件 Token）推送完整配置；校验失败返回 `422 {"code":"validation_failed","error":"...","fields":{...}}`。
- **插件回写自己的配置**：通过 Bridge `PATCH /internal/host/v1/settings/self`（需要 `config.own` 权限），例如懒人 Cookie 保活刷新后回写 `lazyCookie`。只允许更新 `configSchema` 中声明的字段，宿主会校验并持久化；不要尝试写其他插件配置或任意数据库键。

---

## 3. 市场索引 `leting-market.json` 与发布（单仓多插件）

每个市场源仓库的 `main` 分支根目录必须存在唯一的 `leting-market.json`（≤1MB）；`plugins` 数组可以登记多个插件，宿主会一次读取并合并展示。资源统一放在来源仓库的 GitHub Release，资产 URL 必须指向来源仓库本身。

- 单仓多插件时，每个插件条目仍必须有独立的 `id`、`repo`（与市场源仓库一致）和 `versions` 列表。
- 推荐发布 tag 格式：`<slug>-v<version>`（如 `scraper-v1.0.3`、`ai-v1.0.1`）；tag 必须与 `plugins/<slug>/manifest.json` 的 `version` 一致。
- 新增插件必须先在根目录 `leting-market.json` 中登记插件元数据条目（`versions: []`），再打 tag 由工作流回填实际版本与资产。
- 仓库内插件目录名与小写 slug 对应，发布工作流根据 tag 前缀定位 `plugins/<slug>/`。

### 3.0 私有库与公开库

- 公开插件仓库：`Mr-Joker-h/leting-plugins`，承载 SDK、模板、契约文档、校验工具、发布工作流与公开插件。
- 私有插件仓库：`Mr-Joker-h/leting-plugins-private`，仅个人使用，当前包含 `plugins/scraper`（`com.leting.scraper`）与 `plugins/ai`（`com.leting.ai`）。
- 两个仓库使用完全相同的协议与发布契约；私有插件不得把密钥、内网信息写入公开仓库。

### 3.1 索引结构

```json
{
  "schemaVersion": 1,
  "generatedAt": "2026-12-25T00:00:00Z",
  "plugins": [
    {
      "id": "com.example.scraper",
      "name": "示例刮削插件",
      "summary": "一句话简介",
      "description": "完整描述（≤4096 字符）",
      "author": "example",
      "homepage": "https://github.com/example/leting-plugin-example",
      "icon": "data:image/svg+xml;base64,PHN2ZyB4bWxucz0i...",
      "repo": "example/leting-plugin-example",
      "tags": ["scraper", "metadata"],
      "capabilities": ["scraper"],
      "versions": [
        {
          "version": "1.0.0",
          "minHostVersion": "0.1.1",
          "apiVersion": 1,
          "releasedAt": "2026-12-25T00:00:00Z",
          "notes": "首个版本",
          "assets": {
            "linux/amd64": {
              "url": "https://github.com/example/leting-plugin-example/releases/download/v1.0.0/leting-plugin-example_1.0.0_linux_amd64.tar.gz",
              "size": 1234567,
              "sha256": "64位小写hex"
            },
            "linux/arm64": { "url": "...", "size": 1, "sha256": "..." },
            "windows/amd64": { "url": "...", "size": 1, "sha256": "..." }
          }
        }
      ]
    }
  ]
}
```

校验要点：

- `repo` 必须与市场源仓库（大小写不敏感）一致，禁止跨仓库指向。
- 版本号 `x.y.z`；`apiVersion` 必须为 `1`；每插件最多 50 个版本，按语义版本降序。
- 平台资产 key 仅支持 `linux/amd64`、`linux/arm64`、`windows/amd64`；`size` 必须 `>0` 且 `≤100MB`；`sha256` 为 64 位小写十六进制。
- 资产 URL 仅允许 `https`，域名为 GitHub 白名单（`github.com`、`objects.githubusercontent.com`、`release-assets.githubusercontent.com`、`github-releases.githubusercontent.com`），且路径必须指向**同一来源仓库**的 Release 资产。
- `icon` 可选：采用内联 data URI（`data:image/svg+xml;base64,...` 或 `data:image/png;base64,...`，解码后 ≤64KB），不要使用外部图片 URL；非法图标会被忽略并回退首字母显示。

### 3.1.1 插件图标规范（必须遵循）

每次新增插件都必须设计专属图标，风格统一参考私有插件仓库 `Mr-Joker-h/leting-plugins-private` 中 `plugins/scraper/web/icon.svg` 与 `plugins/ai/web/icon.svg`：

- 画布固定 `128×128` SVG（`viewBox="0 0 128 128"`），带 `role="img"` 与中文 `aria-label`；
- 底板为 `x=4 y=4 width=120 height=120 rx=28` 的深色渐变圆角方形，叠加顶部柔和径向高光与 `1.5px` 同色系半透明描边；
- 中心用简洁的几何化符号表现插件能力（如书本、TV、建筑、人物关系图），不使用文字；
- 主色沿用暖棕橙体系 `#F4EDE4` / `#F0B76F` / `#E8A75D` / `#FFE2AE`，可按插件特性增加低饱和辅色（紫、青、蓝、珊瑚等），并搭配 1–3 个星芒或光点；
- 需保证 48px 小尺寸下仍清晰可辨，不直接复制已有插件图案；
- 源文件固定放在 `plugins/<slug>/web/icon.svg`，并使用 `python scripts/embed_icon.py --slug <slug>` 将内联 base64 data URI 回填到根目录 `leting-market.json` 对应条目的 `icon` 字段；发布时 `scripts/update_market.py` 也会自动从 `web/icon.svg` 同步。

### 3.2 安装包格式

建议命名：`<binaryName>_<version>_<goos>_<goarch>.tar.gz`（三平台）。包内固定结构：

```text
manifest.json
bin/<goos>_<goarch>/<binaryName>           # Windows 为 <binaryName>.exe
web/...                                     # 可选，插件静态页面与资源
LICENSE
```

宿主安全解包规则：拒绝绝对路径、`..`、盘符、符号链接/硬链接/设备文件、超限条目（≤2000 个）、超大文件（单文件 ≤100MB、解压总计 ≤300MB）；先解到临时目录再原子移动。二进制应以 `CGO_ENABLED=0` 静态编译，确保 NAS 容器运行。

### 3.3 GitHub Actions 发布流程

官方仓库根目录 `.github/workflows/release.yml` 在推送 tag `<slug>-v<version>`（如 `scraper-v1.0.3`）时：

1. 根据 tag 前缀定位 `plugins/<slug>/`，校验 `manifest.json` 的 `version` 等于 tag 去掉 `<slug>-v`；
2. 在插件目录执行 `go test ./...`、`go vet ./...`；
3. 交叉编译三平台并打 `.tar.gz`；
4. 创建 GitHub Release 并上传资产；
5. 运行 `scripts/update_market.py` 计算实际资产的 `size` 与 `sha256`，读取 `minHostVersion`/`apiVersion`，更新 `main` 分支根目录 `leting-market.json` 中对应插件条目（保留历史版本、追加/替换当前版本、按语义版本降序、资产 URL 指向本仓库）；若存在 `plugins/<slug>/web/icon.svg`，会同步更新条目的 `icon` data URI，随后提交推送；
6. 注意加 `permissions: contents: write`（创建 Release 与 push main）。

同一时刻不要并发推送多个插件 tag（根索引写入存在竞争），应逐个发布并等待工作流完成后推送下一个 tag。

本地打包可使用仓库根目录 `scripts/package.ps1 -Plugin <slug>`；需要更新索引时加 `-UpdateMarket`（依赖 `scripts/update_market.py`）。

私有仓库需要在乐听后台「插件 → GitHub Token」配置最小权限 Token（经典 PAT 需要 `repo` 读取权限；Fine-grained 需要选择目标仓库并授予 `Contents: Read`）。宿主在 raw 拉取失败/5xx 时会回退 GitHub Contents API，Release 资产通过 GitHub API 下载，仍执行大小与 SHA256 校验。

---

## 4. 插件进程协议

### 4.1 启动与环境变量

宿主启动命令：`<install>/bin/<goos>_<goarch>/<binaryName> --listen 127.0.0.1:0`。插件必须只绑定显式回环地址，拒绝空 host（如 `:18080`）、`0.0.0.0` 或外部地址。

宿主注入环境变量（白名单）：

| 变量 | 说明 |
|---|---|
| `LETING_PLUGIN_ID` | 插件 ID |
| `LETING_PLUGIN_VERSION` | 插件版本 |
| `LETING_DATA_DIR` | 插件数据目录（已创建，权限 0700，必须可写；持久化在 `DATA_DIR/plugins/data/<id>`） |
| `LETING_PLUGIN_TOKEN` | 宿主调用插件时的 Bearer Token（入站请求必须常量时间比较校验） |
| `LETING_HOST_API_URL` | 宿主内部 API 地址（如 `http://127.0.0.1:54321`） |
| `LETING_HOST_API_TOKEN` | 访问宿主内部 API 的 Bearer Token |
| `LETING_HOST_VERSION` | 宿主版本（可用于 User-Agent） |

另会透传白名单旧环境变量（如 `SCRAPER_*`、`LAZY_COOKIE_KEEPALIVE_INTERVAL`、`HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`、`TZ`）。**不会**注入 `DATABASE_URL`、`ADMIN_PASSWORD`、`RELEASE_UPLOAD_TOKEN`、`PLUGIN_MARKET_GITHUB_TOKEN`、`COOKIE_SECURE` 等宿主敏感变量。

### 4.2 握手与生命周期

1. 进程启动后监听 `--listen` 指定地址，并在 **stdout 输出单行 JSON**：
   ```json
   {"type":"ready","protocol":1,"id":"com.example.scraper","version":"1.0.0","port":53211}
   ```
   宿主会校验 `protocol/id/version` 与该插件 manifest 一致，端口在合法范围；15 秒内未握手视为启动失败。
2. stdout 仅用于协议行；日志必须写 **stderr**（宿主按行脱敏写入 `DATA_DIR/plugins/logs/<id>.log`，5MB 轮转，带时间戳）。不要把 Token/Cookie/API Key 写入日志。
3. 插件应监听 **stdin EOF**：宿主进程退出/管道关闭后 2 秒内自行退出，防止孤儿进程。
4. 宿主会定时 `GET /v1/health`（30s 一次，3s 超时，连续 3 次失败重启；退避 1/2/4/8/16/30s，10 分钟 5 次转 error）。
5. 宿主停止时先 `POST /v1/shutdown`，等待退出，再强制结束。

### 4.3 插件入站端点（均需 `Authorization: Bearer <LETING_PLUGIN_TOKEN>`）

| 方法与路径 | 说明 |
|---|---|
| `GET /v1/health` | `{"status":"ok","protocol":1,"uptimeMs":123}` |
| `GET /v1/manifest` | 返回包内 manifest |
| `GET /v1/config` | 返回当前生效配置视图（secret 不回显明文，返回 `{set,last4}`） |
| `PUT /v1/config` | body `{"values":{...}}`；校验失败返回 422 `{code:"validation_failed",error,fields}` |
| `POST /v1/events` | 宿主投递事件（见第 7 节）；2xx 视为确认，否则宿主重试（1s/5s/30s，最多 3 次） |
| `POST /v1/migrate` | 首次启用时的旧数据迁移（可选实现；收到返回 `{ok:true,imported:{...}}`；宿主记录 `plugin_migrations` 后不重复调用） |
| `POST /v1/rpc` | 宿主/跨插件 RPC：`{"method":"...","params":{...},"context":{...}}` → `{"ok":true,"result":{...}}` 或 `{"ok":false,"error":{"code":"...","message":"..."}}` |
| `POST /v1/shutdown` | 优雅退出 |

### 4.4 代理业务路由

宿主前端通过 `/api/plugins/<pluginId>/proxy/<path>` 访问插件；宿主将请求转发到插件的 `/plugin/<path>`（方法、查询串、请求体保留，请求体默认限 1MB，响应限 8MB）。宿主会剥离客户端同名头并注入：

- `Authorization: Bearer <插件自身进程 Token>`（这是宿主发给插件的认证；与用户 UI Token 不同）
- `X-Leting-Plugin-Id`、`X-Leting-User-Id`、`X-Leting-User-Role`、`X-Leting-User-Perms`（JSON：`{"admin":bool,"contentEdit":bool,"novelAccess":bool,"bookEdit":bool}`）、`X-Leting-Request-Id`
- **不转发 Cookie**。

插件代理路由应至少按 `X-Leting-User-Perms` 做粗粒度角色判断，并把用户身份透传给宿主内部 API 做资源级校验（见 5.2）。

---

## 5. 宿主内部 API（Bridge）

### 5.1 基础

- 基地址：`LETING_HOST_API_URL + "/internal/host/v1"`
- 认证：`Authorization: Bearer <LETING_HOST_API_TOKEN>`（宿主识别插件身份并按 manifest 权限校验）
- 错误格式：`{"code":"...","error":"..."}`（部分校验错误带 `fields`）；`401/403/404/400/422` 按语义处理；错误信息已脱敏，不会包含 token/路径/SQL。
- 请求/响应体 JSON，上传图片使用原始字节（`Content-Type: image/jpeg|png|webp`，≤5MB）。
- 不要在插件内直连数据库或读取宿主文件系统；所有实体数据通过下列端点访问。

### 5.2 操作者身份 `X-Leting-Acting-User-Id`

Bridge 支持可选的 `X-Leting-Acting-User-Id: <用户ID>` 请求头：

- **由用户代理请求触发**的 Bridge 调用（例如读取实体用于候选搜索、写回元数据/封面/头像）必须从入站代理请求的 `X-Leting-User-Id` 解析正整数并携带该头；宿主会加载用户并执行**资源级权限校验**（书库查看/编辑权限、小说权限、内容编辑权限、作者/演播者可见性等），超出权限返回 403。
- **系统上下文**（事件、定时/后台自动刮削、跨插件 RPC、插件自身配置回写等）不要携带该头；此时按插件 manifest 权限执行。
- 不要把该头写入日志/URL；只使用入站 `X-Leting-User-Id`，不要让用户输入控制它。
- 宿主返回 403 时插件代理应原样返回 403 中文错误，不要包装成 500。

### 5.3 端点清单

| 方法与路径 | 所需权限 | 说明 |
|---|---|---|
| `GET /books/{id}` | `books.read` | 返回书籍详情（`id,libraryId,title,author,narrator,description,seriesName,genres,styles,tags,hasCover,coverPath,coverSource,manualEdited,updatedAt,scrapeProvider,scrapeUrl`） |
| `GET /books?missing=metadata&limit=N` | `books.read` | 返回缺失元数据的书籍 `{"items":[{"id","title","author","narrator","missing":[...]}]}`（根据 acting user 过滤可访问书库；系统上下文返回全部） |
| `PATCH /books/{id}` | `books.write` | 局部更新白名单字段：`title,author,narrator,description,publisher,seriesName,genres,styles,tags`（仅传需要修改的字段；未传字段保持原值；`publisher` 字段校验后忽略因为旧表无该列） |
| `POST /books/{id}/cover` | `covers.write` | body 为图片字节，写入封面并记录来源 |
| `POST /books/{id}/cover/clear` | `covers.write` | 清除封面 |
| `GET /novels/{id}` | `novels.read` | 返回小说详情（字段参考书籍，小说无 narrator；`title,author,description,seriesName,genres,styles,tags` 等） |
| `GET /novels?missing=metadata&limit=N` | `novels.read` | 缺失元数据小说列表 `{"items":[...]}`（按操作者权限过滤） |
| `PATCH /novels/{id}` | `novels.write` | 局部更新白名单字段（同小说字段） |
| `POST /novels/{id}/cover`、`/cover/clear` | `covers.write` | 封面上传/清除 |
| `GET /authors?limit=N`、`GET /authors/{id}` | `authors.read` | 作者列表/详情（按操作者可见性过滤） |
| `PUT /authors/{id}` | `authors.write` | 更新白名单字段：`bio`、`avatarPath`（必须为 `covers/` 下合法相对路径）、`scrapeProvider`、`scrapeUrl` 等；未提供字段保持原值 |
| `POST /authors/{id}/avatar` | `covers.write` | 上传头像（jpg/png/webp，≤5MB） |
| `GET /narrators?limit=N`、`GET /narrators/{id}`、`PUT /narrators/{id}`、`POST /narrators/{id}/avatar` | `narrators.*` / `covers.write` | 演播者，同上 |
| `GET /classifications/options` | `classifications.read` | 返回分类词表（`genres`/`styles`/`tags` 可选项；有操作者时按其可见范围） |
| `POST /classifications/validate` | `classifications.read` | body `{genres,styles,tags}`，校验并返回 `{ok:true,genres,styles,tags}`；有操作者时需 `admin` 或 `contentEdit` |
| `GET /capabilities` | 任意有效插件 | 返回当前运行插件与其 `provides`：`{"plugins":[{"id":"...","provides":["..."]}]}` |
| `GET /scrape/providers` | 任意有效插件 | 返回调用插件自身数据源的有效全局策略（`enabled/sortOrder/intervalSeconds/dailyLimit` 等，按 `sortOrder` 降序，数值越大优先级越高） |
| `POST /plugins/{pluginId}/rpc` | 调用方 `consumes` 包含目标 `provides` 中某项 | 跨插件可选能力调用，body `{method,params}`；深度 1（目标插件不能再次跨插件调用）；目标未运行/能力不匹配返回错误 |
| `PATCH /settings/self` | `config.own` | 回写调用插件自己的配置：body `{"values":{字段:值}}`；仅允许 manifest `configSchema` 已声明字段；未知字段 400 `unknown_field`，校验失败 422 `validation_failed`；secret 字段用空串/`null` 清除；返回 `{"ok":true,"updated":["字段名"]}`，不回传值；不会再次推送 `/v1/config` |
| `POST /audit` | 任意有效插件 | 插件写审计（body `{action,detail}`，禁止放敏感信息） |

### 5.4 常见错误处理

- `404`：实体不存在或对当前操作者不可见（宿主可能返回 404 以避免枚举）。
- `403`：缺少 manifest 权限或操作者无资源权限（`{"code":"forbidden",...}`）。
- `400/422`：字段非法/校验失败，响应可能包含 `fields`。
- 宿主内部 API 地址仅本机回环；不要将内部 API Token 暴露给插件前端页面/日志/错误消息。

---

## 6. 事件

宿主在扫描入库后派发事件（插件需在 manifest `events.subscribe` 中声明）：

| 事件 | payload 示例 | 触发时机 |
|---|---|---|
| `book.ingested` | `{"kind":"book","ids":[1,2],"libraryId":3}` | 有声书扫描新增书籍后 |
| `novel.ingested` | `{"kind":"novel","ids":[10],"folderId":2}` | 文字小说索引新增后 |
| `notification.created` | `{"notificationId":12,"kind":"library_scan","title":"有声书库扫描完成","content":"…","link":"/libraries/1","audience":"admin","recipients":[{"id":1,"username":"admin","displayName":"管理员","role":"admin"}],"siteUrl":"https://leting.example.com"}` | 站内通知写入后（`audience` 为 `user` 表示通知发起人，`admin` 表示管理员）；宿主已按通知中心统一设置过滤消息接收人与通知类型，并附带 `siteUrl` |

要求：

- 消息接收人、通知类型过滤、站点访问地址与启用的通知渠道由宿主「通知中心 → 通知设置」统一维护（`GET/PUT /api/notifications/settings`，仅管理员）；`GET /api/notifications/channels` 返回已安装且启用的通知插件渠道供勾选。宿主在派发 `notification.created` 前完成过滤并按勾选的插件 ID 定向发送；通知插件配置中只保留自身必需的单渠道凭据、目标地址与插件开关，不要重复定义通用字段。
- 插件必须按 `eventId`/实体 ID **幂等**处理事件（重试可能重复投递）。
- 事件处理是系统上下文，回调 Bridge 不要携带 `X-Leting-Acting-User-Id`。
- 自动刮削类插件建议为有声书/文字小说分别提供“开启自动刮削（定时）”和“扫描入库后自动刮削”两个独立开关，并在事件到来时仅当对应 kind 的开关开启才入队。
- 事件投递为最多 3 次重试（1s/5s/30s），2xx 即确认；离线期间事件不持久化（插件启动后可自行扫描缺失项补队列）。

---

## 7. 插件前端接入（iframe / schema）

### 7.1 两种槽位

- **schema 槽位**：宿主用内置 `SchemaForm` 按插件 `configSchema`/`ui.schemas` 渲染设置表单，适合凭据、开关、文本域（如 AI 提示词）。无需插件提供前端文件。
- **iframe 槽位**：插件在安装包 `web/` 提供原生静态 HTML/CSS/JS 页面；宿主在弹层/设置标签中嵌入 iframe。

### 7.2 iframe 页面约定（重要）

宿主的 iframe 使用 `sandbox="allow-scripts allow-forms"`（**没有 `allow-same-origin`**），因此插件页面处于 **opaque origin**，不能依赖宿主的会话 Cookie、localStorage 或同源访问。必须遵守：

1. **静态资源使用相对路径**：页面内用 `./x.js`、`../assets/theme.css` 等相对路径引用 `web/` 下的 JS/CSS/图片；不要使用以 `/api/...` 开头的绝对路径引入自身资源，也不要引用外部 CDN/字体/图片。
2. **不写内联脚本**：`script-src` 不允许内联脚本，JS 必须放在独立 `.js` 文件；样式放独立 `.css`（内联 style 属性可接受，CSS 内联 `style-src 'unsafe-inline'` 允许）。
3. **不要依赖 Cookie 加载资源**：宿主通过短期 UI Token 路径提供静态资源（宿主前端会生成 `/api/plugins/<id>/ui/s/<token>/<page>` 并在 hash 中附带参数），相对资源会自动继承该路径；插件代码无需自行处理。
4. **读取运行参数**：页面从 `location.hash` 解析查询参数（`URLSearchParams`）：
   - `api`：宿主外部 origin（如 `http://nas:8080`）
   - `t`：短期 UI Token（约 10 分钟过期）
   - `pid`：插件 ID
   - `ctx`：URL 编码的 JSON 上下文（如 `{"kind":"book","id":123,"title":"..."}`，插件设置页为 `{}`）；`embedded=true` 表示处于设置弹层嵌入模式（可据此精简页面标题/内边距）
   - `r`：可选路由片段；`theme`：`dark`/`light`；`exp`：过期时间戳
5. **调用插件业务接口**：使用宿主代理，带 Bearer UI Token，不要带 Cookie：
   ```js
   const p = new URLSearchParams(location.hash.slice(1))
   const api = p.get("api") || location.origin
   const token = p.get("t") || ""
   const pid = p.get("pid") || "com.example.plugin"
   const ctx = JSON.parse(decodeURIComponent(p.get("ctx") || "%7B%7D"))
   const base = `${api}/api/plugins/${pid}/proxy`
   const res = await fetch(`${base}/my/route`, {
     method: "POST",
     headers: {
       "Content-Type": "application/json",
       "Authorization": "Bearer " + token,
     },
     body: JSON.stringify({ ... }),
   })
   ```
   宿主对带有效 Bearer 的 `Origin: null` 请求返回 `Access-Control-Allow-Origin: null`（无 credentials），并处理 OPTIONS 预检。
6. **不要直接访问宿主会话 API**（如 `/api/books/...`）：iframe 没有会话 Cookie；所有数据读写必须经插件代理路由，由插件后端带 `X-Leting-Acting-User-Id` 调用宿主 Bridge 完成。
7. **安全输出**：所有动态文本用 `textContent`/安全 DOM 构建，禁止 `innerHTML` 拼接不可信数据（候选标题、简介、日志等）；设置 `referrerpolicy="no-referrer"` 由宿主响应头已完成。
8. **通知宿主刷新**：写回成功后向父窗口发送 `window.parent.postMessage({type:"leting:applied", pluginId: pid}, "*")`（宿主只接受 `event.source === iframe.contentWindow` 的消息；可附带 `notify` 纯文本提示）。关闭/过期后宿主会卸载 iframe。
9. **主题/样式**：统一使用暖棕暗色色板（背景 `#100E0C`、表面 `#1A1714`/`#221E1A`、主色 `#E8A75D`/`#F0B76F`、文字 `#F4EDE4`/次要 `#A79C8F`），不依赖外部字体/图片；页面应适配弹层宽高与窄屏。
10. **响应的 CSP**：宿主为插件 UI 页面设置专用 CSP：`sandbox allow-scripts allow-forms; default-src 'none'; script-src 'self' <宿主origin>; style-src 'self' 'unsafe-inline' <宿主origin>; img-src 'self' data: blob: <宿主origin>; connect-src 'self' <宿主origin>; font-src 'self' data: <宿主origin>; frame-ancestors 'self'; base-uri 'none'; form-action 'none'`。不要尝试外链请求；`web/` 下文件类型仅支持 html/js/mjs/css/json/svg/png/jpg/webp/gif/ico/woff/woff2/txt。

### 7.3 设置弹层

管理员的「插件 → 我的插件 → 设置」会打开插件设置弹层：

- 插件贡献的 `admin.settings.tab` 槽位按 `order` 排序成为标签（schema 标签渲染表单，iframe 标签嵌入页面）；
- 插件没有任何 `admin.settings.tab` 槽位时回退显示 `configSchema` 通用表单。

---

## 8. 刮削插件契约（scraper）

### 8.1 定位与 manifest

- `capabilities: ["scraper"]`，建议 `provides: ["scraper.metadata","scraper.autoscrape"]`，可选 `consumes: ["ai.assist"]`。
- 权限：`books.read/write`、`novels.read/write`、`authors.read/write`、`narrators.read/write`、`covers.write`、`classifications.read`、`config.own`、`ui.serve`（如果提供 iframe 页面）。
- 槽位建议：
  - `admin.settings.tab`（schema，`schema: "config"`，标题「平台凭据」）：凭据与超时/代理等配置。
  - `admin.settings.tab`（iframe，标题「自动刮削」）：自动刮削开关、日志、队列、Cookie 保活等页面。
  - **不要**声明实体刮削槽位（`book.detail.scrape` / `book.edit.scrape` / `novel.*.scrape` / `author.detail.panel` / `narrator.detail.panel` 由宿主统一聚合面板负责；AI 插件才使用人物/分类槽位）。
- 不要实现自己的平台优先级全局 UI 作为唯一入口：宿主「系统设置 → 刮削设置 → 平台策略」是跨插件权威策略；插件的自动刮削应读取宿主策略（见 8.4）。

### 8.2 必需 RPC：`scraper.providers.list`

`POST /v1/rpc`：

```json
{"method":"scraper.providers.list","params":{}}
```

返回（`result`）：

```json
{
  "providers": [
    {"id":"ximalaya","label":"喜马拉雅","kinds":["book","narrator"]},
    {"id":"douban","label":"豆瓣读书","kinds":["book","novel","author","narrator"]},
    {"id":"googlebooks","label":"Google Books","kinds":["book","novel"]}
  ]
}
```

要求：

- `id` 仅插件内唯一、小写字母数字/下划线/连字符；宿主全局 key 为 `<pluginId>/<providerId>`，不同插件可使用相同 `id`（如都提供 `ximalaya`）。
- `kinds` 是该平台实际支持的实体类型（`book`/`novel`/`author`/`narrator`）；宿主据此在对应类型的手动刮削里筛选和排序。
- `label` 用于前端平台 Tab（如「喜马拉雅」「懒人听书」）。
- 可选 `defaultIntervalSeconds`（1-86400）与 `defaultDailyLimit`（1-100000）声明该平台推荐默认限流值；未声明时宿主按平台 ID 使用内置推荐值，未知平台回退 5 秒 / 1000 次。

### 8.3 必需 RPC：`scraper.candidates.search`

请求：

```json
{
  "kind": "book",
  "providers": ["ximalaya", "lazy"],
  "query": {
    "id": 123,
    "title": "史上第一混搭",
    "author": "张小花",
    "narrator": "",
    "description": "",
    "name": "",
    "query": ""
  }
}
```

- `kind`：`book`、`novel`、`author`、`narrator` 之一；`author`/`narrator` 使用 `query.name`（实体名称），`book`/`novel` 使用标题/作者等字段。
- `providers`：宿主只传入当前启用且属于该插件、适用于该 kind 的 `providerId` 列表，按全局优先级排序；**插件只能搜索并返回这些 platform 的结果**；缺省/为空时可搜索本插件该 kind 的全部平台。
- 宿主可能并发调用多个插件并聚合结果。

返回（`result`）：

```json
{
  "results": [
    {
      "provider": "ximalaya",
      "label": "喜马拉雅",
      "candidates": [
        {
          "provider": "ximalaya",
          "title": "史上第一混搭",
          "author": "张小花",
          "narrator": "蚱蜢",
          "description": "……",
          "coverUrl": "https://...",
          "sourceUrl": "https://...",
          "genres": "都市",
          "styles": "搞笑",
          "tags": "完结"
        }
      ],
      "error": "",
      "note": ""
    }
  ]
}
```

- book/novel 候选字段：`provider,title,author,narrator,description,coverUrl,sourceUrl,genres,styles,tags,classificationSource?,classificationFallback?,analysis?,confidence?`（字符串字段可为空）。
- author/narrator 候选字段：`provider,name,bio,avatarUrl,sourceUrl`。
- 每个请求的 `provider` 都必须有一条结果条目；单平台失败写入该条目的 `error`（中文友好文案，脱敏），**不要让整个 RPC 失败**；`candidates` 始终是数组（不能 `null`），无结果返回 `[]`。结果顺序与请求 `providers` 顺序一致。
- 宿主会为没有返回的 provider 自动生成错误条目；候选数量每个 provider 上限 50。
- 宿主将每个结果/候选包装成全局 provider key 用于前端分组与应用记录；前端保持按平台 Tab 展示（平台名+候选数）和「使用此元数据 / 仅引用封面图 / 完全覆盖」的原有填充方式由宿主统一面板完成——**插件的 RPC 只负责返回候选数据，不需要实现实体刮削 UI**。

### 8.4 全局平台策略与自动刮削

- 手动刮削时宿主负责按全局策略决定启用平台与调用顺序，插件无需自己维护跨插件优先级。
- 自动刮削由刮削插件实现调度/队列/日志/平台限流/凭据与 Cookie 保活；执行前调用：
  ```
  GET {LETING_HOST_API_URL}/internal/host/v1/scrape/providers
  Authorization: Bearer <LETING_HOST_API_TOKEN>
  ```
  返回调用方插件自身 provider 的有效策略列表：
  ```json
  {"providers":[{"pluginId":"com.example.scraper","providerId":"ximalaya","label":"喜马拉雅","kinds":["book","narrator"],"enabled":true,"sortOrder":10,"intervalSeconds":5,"dailyLimit":1200}]}
  ```
  `enabled=false` 的平台不要调用；`sortOrder` 越大优先级越高；`intervalSeconds/dailyLimit` 未自定义时返回宿主推荐默认值，插件按返回的正值执行。接口失败/404 时可回退插件本地策略（不能阻断刮削）。
- 自动刮削配置建议提供（在 iframe 页面通过代理保存，也可放插件数据目录）：
  - 有声书（book）与文字小说（novel）各自独立的 `enabled`（定时自动刮削）与 `autoOnIngest`（扫描入库后入队）开关；
  - 定时间隔、平台策略（若仍保留本地 UI，应说明以宿主全局策略优先）、最大条目数等。
- 事件：订阅 `book.ingested` / `novel.ingested`，按各自 `autoOnIngest` 决定是否入队；处理必须幂等。
- 通过 Bridge 获取待刮削项：`GET /internal/host/v1/books?missing=metadata&limit=...` / `novels?...`；系统上下文不带 acting user。
- 写回元数据：经 Bridge `PATCH /books/{id}`、`PATCH /novels/{id}`、`PUT /authors/{id}`、`PUT /narrators/{id}` 以及封面/头像上传接口；用户触发的手动候选/应用请求必须带 `X-Leting-Acting-User-Id`；宿主负责最终字段校验与落库。
- 凭据与配置：平台 Cookie/API Key 放 `configSchema` 的 secret 字段；Cookie 保活刷新成功可通过 `PATCH /internal/host/v1/settings/self` 回写（`{"values":{"lazyCookie":"新值"}}`），避免宿主下次推送旧值覆盖。

### 8.5 与 AI 插件的可选协作

- 若运行中的插件列表（`GET /internal/host/v1/capabilities`）包含提供 `ai.assist` 的插件，且插件 manifest `consumes` 包含 `ai.assist`，刮削插件可调用：
  ```
  POST {LETING_HOST_API_URL}/internal/host/v1/plugins/com.leting.ai/rpc
  Authorization: Bearer <LETING_HOST_API_TOKEN>
  body: {"method":"ai.assist.rankCandidates","params":{...}}
  ```
  或 `ai.assist.classify` / `ai.assist.person`。调用失败、AI 未安装或未配置时必须降级为纯平台刮削，不能阻断主流程；不得强依赖具体插件 ID（可通过 capabilities 查询 `provides` 含 `ai.assist` 的插件 ID）。

### 8.6 代理业务路由建议

- 由 iframe 页面调用的路由统一放 `/plugin/...`，例如 `/plugin/settings/autoscrape`、`/plugin/autoscrape/logs`、`/plugin/autoscrape/run`、`/plugin/lazy-cookie/check` 等；路由内部按 `X-Leting-User-Perms` 校验角色（管理设置/自动刮削通常要求 `admin`；实体刮削通常 `bookEditor`/`contentEditor`）。
- 任何读取/写回实体的 Bridge 调用都要携带 acting user（见 5.2）；系统/后台调用不要携带。

---

## 9. AI 插件契约（ai）

### 9.1 定位与 manifest

- `capabilities: ["ai"]`，`provides: ["ai.assist"]`，不需要 `consumes`。
- 权限：`books.read/write`、`novels.read/write`、`authors.read/write`、`narrators.read/write`、`classifications.read`、`config.own`、`ui.serve`。
- 槽位建议：
  - `admin.settings.tab`：AI 设置（schema，引用 `config`），可带评价/功能开关/提示词字段；
  - `admin.settings.tab`：AI 用量（iframe，展示统计/调用日志/连接测试）；
  - `book.edit.classification`、`novel.edit.classification`（iframe）：分类建议面板；
  - `author.detail.panel`、`narrator.detail.panel`（iframe）：人物分析面板。

### 9.2 配置 schema 要求（参考官方 AI 插件）

- `baseUrl`（string）：OpenAI 兼容地址，空或 `http(s)://...`，自动补 `/chat/completions` 或在已是 `/chat/completions` 时直接使用；
- `apiKey`（string，`format: "secret"`）：可为空（本地模型）；
- `model`（string）：`assistEnabled=true` 时必填；
- `assistEnabled`（boolean，总开关）；`narratorEnabled`、`authorEnabled`、`classificationEnabled`（功能开关，带默认值）；
- `logRetentionDays`（integer，1–365，默认 90）；
- **可编辑提示词**（用户要求）：`classificationPrompt`、`personPrompt`、`descriptionPrompt`（string，`x-widget: "textarea"`，`maxLength: 8000`，**必须提供 `default`，值为内置 system prompt 原文**）。安装时宿主会自动把 `default` 写入 `plugin_settings`，用户在设置里可编辑；配置为空/空白时回退内置默认。允许 `\n\r\t` 与表情，拒绝其他控制字符；超长返回 422 `fields`。
- 未启用/未配置时接口应返回明确错误（如 409 `ai_disabled` / `ai_not_configured`），不要崩溃。

### 9.3 RPC 方法（`POST /v1/rpc`）

| 方法 | params | result 要点 |
|---|---|---|
| `ai.test` | `{}` 或 `{baseUrl?,apiKey?,model?}` | 连接测试结果（模型/耗时/成功标记等），不得返回 API Key |
| `ai.assist.classify` | `{kind,title,author,narrator,description,currentGenres,currentStyles,currentTags,scrapedContext?,vocab?}` | `{genres,styles,tags,reason,kind,model,durationMs,usage}`（分类值仅作为建议，最终由宿主校验） |
| `ai.assist.person` | `{kind:"author"|"narrator", roleLabel?, name, aliases?, works?, workAuthor?, description?, existing?, candidates?, fileNames?, localMetadata?, allowWebSearch?}` | `{analysis,kind,model,durationMs,usage}` |
| `ai.assist.rankCandidates` | `{kind,title,author,narrator,description,styles,tags,candidates:[...],generate?}` | `{candidates:[{...candidate,index,score}],bestIndex,recommendation?}`（`generate=true` 可调用分类/简介生成补全推荐） |

- RPC 返回统一 `{"ok":true,"result":...}`；业务失败可返回 HTTP 200 + `{"ok":false,"error":{"code","message"}}`（或在需要时返回 4xx；调用方应兼容）。
- 系统/RPC 调用不携带 acting user；用户面板触发的宿主内部 API 调用携带 acting user。

### 9.4 代理业务路由建议

- 设置统一由宿主 schema 设置管理（插件不自行持久化持久配置，`PUT /v1/config` 推送后保存插件数据目录副本并立即生效）。
- 用量/日志应保存在插件数据目录（如 JSONL），在代理路由提供 `/plugin/ai/stats`、`/plugin/ai/logs`、`/plugin/ai/test`；日志与错误必须对 API Key 脱敏，不记录明文。
- 面板路由建议：`/plugin/ai/classification/suggest`、`/plugin/ai/person/analyze`、`/plugin/ai/classification/apply`、`/plugin/ai/person/apply`、`/plugin/ai/apply`、`/plugin/ai/assist-status?kind=`；`config-summary` 等含配置信息的端点仅管理员可访问。
- 读取实体/分类词表与写回均通过 Bridge（`GET /books|novels|authors|narrators/{id}`、`GET /classifications/options`、`PATCH /books|novels/{id}`、`PUT /authors|narrators/{id}`）；用户触发调用必须带 `X-Leting-Acting-User-Id`；宿主 403 原样返回代理 403。
- 写入只提交白名单字段：作品分类仅 `genres/styles/tags`，人物仅 `bio`（其余字段由用户在宿主编辑页手动修改）。
- 分类校验：可调用 `POST /internal/host/v1/classifications/validate` 预校验，但最终由宿主校验；若分类值不在现有词表应提示用户或从 `options` 中选择。
- 日志字段参考旧 `ai_usage_logs`：`id,feature,kind,subject,model,status,errorMessage,promptTokens,completionTokens,totalTokens,cachedTokens,durationMs,resultText,createdAt`；迁移数据可用 `legacyId` 去重。

---

## 10. 安全与常见坑

1. **Token/密钥**：`LETING_PLUGIN_TOKEN`、`LETING_HOST_API_TOKEN`、GitHub Token、API Key、Cookie 绝不写入日志、错误消息、页面或 URL；错误响应与日志要脱敏；`configSchema` 中密钥字段用 `format:"secret"`。
2. **权限最小化**：manifest 只申请真正需要的 permissions；不要试图绕过 Bridge 直读宿主数据/数据库。
3. **操作者权限**：由用户请求触发的 Bridge 调用必须携带 `X-Leting-Acting-User-Id`（来自入站 `X-Leting-User-Id`）；不要信任前端/用户输入伪造的用户 ID；系统任务不带该头。否则会出现库级用户越权读写风险，安全审查会阻断。
4. **静态页面**：iframe 是 opaque origin，不携带宿主 Cookie；不要依赖 Cookie 访问宿主接口，使用 hash 里的 `t` 作为 Bearer；用相对路径加载 `web/` 资源；无内联脚本、无外链 CDN；输出文本用 `textContent` 防 XSS。
5. **`ui.serve` 权限**：只要 manifest 声明了 iframe 槽位/页面，必须包含 `ui.serve`，否则 UI 页面返回 404。
6. **启动与进程**：只监听回环地址；正确处理 stdin EOF / shutdown；日志写 stderr；避免并发写同一数据文件（原子写 + 0600/0700）。
7. **外部请求**：只对可信 HTTPS 端点发起请求；图片下载建议做 SSRF 防护（拒绝内网/回环/非 http(s) 协议、限制大小/类型/重定向）；超时与并发要有上限；不要让单个平台失败拖垮整个 RPC。
8. **发布一致性**：tag、`manifest.version`、`leting-market.json` 当前版本与资产 SHA256/size 必须一致；资产 URL 必须指向来源仓库 Release；发布后宿主安装会做 SHA256 常量时间校验、大小校验与安全解包。
9. **私有仓库**：管理员配置的 GitHub Token 需要目标仓库读取权限；未配置 Token 时私有市场源刷新返回 404/错误且不会泄露内部信息。
10. **配置回写**：`PATCH /settings/self` 只能回写自己 manifest 声明的字段，不要企图写入任意 key 或覆盖别的插件配置；审计只记录字段名。
11. **插件版本升级**：修改插件代码后必须升 `version` 并打新 tag，市场索引保留历史版本；升级失败宿主自动回滚旧版本并重启。

---

## 11. 最小可运行 Go 骨架

```go
package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:0", "loopback listen address")
	flag.Parse()
	host, _, err := net.SplitHostPort(*listen)
	if err != nil || (host != "127.0.0.1" && host != "::1" && host != "localhost") {
		log.Fatalf("invalid loopback --listen: %q", *listen)
	}

	pluginID := os.Getenv("LETING_PLUGIN_ID")
	pluginVersion := os.Getenv("LETING_PLUGIN_VERSION")
	pluginToken := os.Getenv("LETING_PLUGIN_TOKEN")
	dataDir := os.Getenv("LETING_DATA_DIR")
	if pluginToken == "" || dataDir == "" {
		log.Fatal("missing LETING_PLUGIN_TOKEN or LETING_DATA_DIR")
	}
	_ = os.MkdirAll(dataDir, 0o700)

	mux := http.NewServeMux()
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			got := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			if subtle.ConstantTimeCompare([]byte(got), []byte(pluginToken)) != 1 {
				http.Error(w, `{"code":"unauthorized","error":"unauthorized"}`, http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	start := time.Now()
	mux.HandleFunc("GET /v1/health", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"status": "ok", "protocol": 1, "uptimeMs": time.Since(start).Milliseconds()})
	}))
	mux.HandleFunc("GET /v1/config", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"values": map[string]any{}})
	}))
	mux.HandleFunc("PUT /v1/config", auth(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Values map[string]any `json:"values"` }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSONStatus(w, http.StatusBadRequest, map[string]any{"code": "invalid_request", "error": "invalid json"})
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("POST /v1/rpc", auth(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		// 按方法实现 providers.list / candidates.search 等
		writeJSON(w, map[string]any{"ok": true, "result": map[string]any{}})
	}))
	mux.HandleFunc("POST /v1/shutdown", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
		go func() { time.Sleep(100 * time.Millisecond); os.Exit(0) }()
	}))
	// TODO: /v1/manifest, /v1/events, /v1/migrate, /plugin/... 代理业务路由

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	// 握手行输出到 stdout（日志必须写 stderr）
	fmt.Printf("{\"type\":\"ready\",\"protocol\":1,\"id\":%q,\"version\":%q,\"port\":%d}\n", pluginID, pluginVersion, port)

	// stdin EOF 自退（宿主退出后不残留进程）
	go func() {
		_, _ = os.Stdin.Read(make([]byte, 1))
		os.Exit(0)
	}()

	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func writeJSON(w http.ResponseWriter, v any) { writeJSONStatus(w, http.StatusOK, v) }
func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
```

实际插件应在此基础上增加：常量时间 Token 校验、`GET /v1/manifest`、`/v1/events`、`/v1/migrate`、业务代理路由 `/plugin/...`、宿主内部 API 客户端（携带 `X-Leting-Acting-User-Id`）、配置 schema 校验与 secret 处理、数据目录原子写等。

### 11.1 使用 Go SDK 与模板（推荐）

公共 SDK 位于公开仓库 `sdk/go`（模块路径 `github.com/Mr-Joker-h/leting-plugins/sdk/go`），提供协议常量、`ReadyLine`/`HealthResponse`/`RPCRequest`/`RPCResponse`/`ConfigView` 等线缆类型、环境变量解析、回环地址校验、常量时间 Token 校验、JSON/错误响应写入与 manifest 基础校验，避免各插件重复定义导致协议漂移。

```go
import plugin "github.com/Mr-Joker-h/leting-plugins/sdk/go"
```

- 复制 `templates/plugin` 作为新插件起点，按模板 README 替换模块路径、插件 ID、二进制名与端口逻辑。
- 契约字段以 `contract/v1/*.schema.json` 为准；提交前运行 `python scripts/validate.py ...`（CI 同样执行）。
- SDK 版本发布 tag 形如 `sdk/go/v0.1.0`；插件应锁定兼容 SDK 版本，不修改 SDK 中已发布的线缆字段（破坏性变更必须提升协议 `apiVersion`）。

---

## 12. 本地开发与联调清单

1. **构建与测试**：`go test ./...`、`go vet ./...`；交叉编译 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64/arm64` 与 `GOOS=windows GOARCH=amd64`。
2. **打包**：按第 3.2 节结构打 `tar.gz`；可在本地运行打包脚本后检查 `tar -tzf` 内容与 `manifest.json` 版本。
3. **手动联调**：
   - 创建临时目录模拟 `LETING_DATA_DIR`，设置 `LETING_PLUGIN_ID`、`LETING_PLUGIN_VERSION`、`LETING_PLUGIN_TOKEN`、`LETING_HOST_API_URL`、`LETING_HOST_API_TOKEN` 启动插件，确认 stdout ready 行、`/v1/health` 200、`PUT /v1/config` 生效；
   - 用真实乐听宿主（管理员后台添加市场源 → 刷新 → 安装/启用）验证：插件状态 `running`、UI 页面 200、代理接口与权限（未登录 401、无权限 403）、日志无敏感信息；
   - 分别用管理员/书库编辑/普通用户/内容编辑账号验证权限矩阵与 `X-Leting-Acting-User-Id` 越权负向场景。
4. **发布前 checklist**：
   - [ ] `manifest.json`：ID/name/version/apiVersion/binaryName/permissions（含 `ui.serve` 若有 iframe）/capabilities/provides/events/configSchema/default 正确；
   - [ ] `leting-market.json`：repo 与来源仓库一致；资产 URL 为来源仓库 Release；size/sha256 与实际资产一致；icon 符合第 3.1.1 节规范（`plugins/<slug>/web/icon.svg` 与合法 data URI 一致）；历史版本保留并按语义版本降序；
   - [ ] 三平台包结构与二进制命名正确；
   - [ ] RPC 方法名/参数/返回结构符合本指南；单平台失败隔离、`candidates` 非 null；
   - [ ] 用户触发 Bridge 调用带 `X-Leting-Acting-User-Id`，系统/后台不带；宿主 403 正确映射；
   - [ ] Secret/Token/Cookie 全链路脱敏；iframe 无内联脚本/外链，使用相对资源与 Bearer token；
   - [ ] 自动刮削有声书/小说各自的 `enabled` 与 `autoOnIngest` 开关生效；懒人 Cookie（如涉及）回写宿主设置；
   - [ ] AI 提示词带默认值、可编辑、清空回退默认、超长 422；API Key 不回显；
   - [ ] 卸载/停用后宿主无残留入口、无外呼；重新启用设置与数据按预期保留/清理。

---

## 13. 参考实现与仓库

- 公共 SDK、模板、契约与公开插件库：`https://github.com/Mr-Joker-h/leting-plugins`
  - `sdk/go`：Go SDK（`github.com/Mr-Joker-h/leting-plugins/sdk/go`）
  - `templates/plugin`：最小可运行插件模板
  - `contract/v1`：`manifest.schema.json`、`market-index.schema.json`
  - `scripts/validate.py`：契约校验脚本
- 私有插件库（仅个人使用，已归档旧单插件仓库 `leting-plugin-scraper` / `leting-plugin-ai`）：`https://github.com/Mr-Joker-h/leting-plugins-private`
  - `plugins/scraper/`（`com.leting.scraper`，当前 `1.0.5`）：完整刮削能力参考实现，插件图标风格参考 `plugins/scraper/web/icon.svg`
  - `plugins/ai/`（`com.leting.ai`，当前 `1.0.1`）：完整 AI 能力参考实现，插件图标风格参考 `plugins/ai/web/icon.svg`
  - 根目录 `leting-market.json` 为多插件市场索引，根目录 `.github/workflows/release.yml` 为统一发布工作流

私有仓库查看/协作需具备对应 GitHub 权限；在乐听中作为市场源使用时需先配置可读取该仓库的 GitHub Token（经典 PAT 需要 `repo`；Fine-grained 需要 `Contents: Read`）。
