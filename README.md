# 乐听插件库（leting-plugins）

乐听（LeTing）公开插件仓库，包含插件开发契约、Go SDK、最小模板、市场索引与后续公开插件。

- 插件开发权威指南：[`docs/PLUGIN_DEVELOPMENT.md`](docs/PLUGIN_DEVELOPMENT.md)
- 机器可读契约：[`contract/v1/`](contract/v1/)（manifest 与市场索引 JSON Schema）
- Go SDK：[`sdk/go/`](sdk/go/)（`github.com/Mr-Joker-h/leting-plugins/sdk/go`）
- 起步模板：[`templates/plugin/`](templates/plugin/)
- 校验脚本：[`scripts/validate.py`](scripts/validate.py)
- 市场索引：[`leting-market.json`](leting-market.json)（可作为乐听后台「插件 → 市场源」地址：`Mr-Joker-h/leting-plugins`）

个人私有插件库（刮削、AI 两个现有插件）位于 `Mr-Joker-h/leting-plugins-private`，使用与本文相同的契约。

## 首方官方元数据插件（公开）

每个数据源独立成插件，仅调用官方文档化 HTTPS 接口（不使用 Cookie），共享运行时 `internal/officialplugin`：

| 插件 | 目录 | 插件 ID | Provider ID | 支持类型 | Key 配置 |
|---|---|---|---|---|---|
| Google Books 元数据 | `plugins/metadata-googlebooks/` | `com.leting.metadata.googlebooks` | `googlebooks` | book、novel | `googleBooksApiKey`（secret，可选） |
| Open Library 元数据 | `plugins/metadata-openlibrary/` | `com.leting.metadata.openlibrary` | `openlibrary` | book、novel、author | 无 Key；`contactEmail`（可选） |
| Bangumi 元数据 | `plugins/metadata-bangumi/` | `com.leting.metadata.bangumi` | `bangumi` | book、novel | `bangumiAccessToken`（secret，可选） |
| Internet Archive 元数据 | `plugins/metadata-internetarchive/` | `com.leting.metadata.internetarchive` | `internetarchive` | book、novel | 无 Key；`contactEmail`（可选） |
| Wikidata 人物元数据 | `plugins/metadata-wikidata/` | `com.leting.metadata.wikidata` | `wikidata` | author、narrator | 无 Key；`contactEmail`（可选） |

通知插件（M2）与播客/RSS 插件（M3）的完整方案见主仓库 `F:\audio\docs\PLUGIN_ECOSYSTEM_PLAN.md`（随乐听主仓库发布）。

## 核心模式：一个仓库 = 一个市场源，索引列出多个插件

乐听在后台添加一个 GitHub 仓库作为市场源后，只读取该仓库默认分支（`main`）根目录的 `leting-market.json`，再一次性展示其中 `plugins` 数组登记的全部插件；真正安装时按索引里的 GitHub Release 资产 URL 下载、校验 `size` 与 `sha256`、安全解包并启动独立插件进程。

```text
leting-plugins/
├─ leting-market.json          # 根目录唯一市场索引（多插件）
├─ plugins/<slug>/             # 一个插件一个目录
│  ├─ manifest.json
│  ├─ cmd/<binary>/main.go
│  ├─ web/...
│  └─ README.md
├─ scripts/
│  ├─ package.ps1              # 本地三平台打包
│  ├─ update_market.py         # 按真实资产 size/sha256 回填索引并同步图标
│  ├─ embed_icon.py            # 将 web/icon.svg 回填为市场索引 icon data URI
│  └─ validate.py              # 契约校验
├─ contract/v1/                # JSON Schema
├─ sdk/go/                     # Go SDK（独立 go.mod）
├─ templates/plugin/           # 最小插件模板
└─ .github/workflows/
   ├─ release.yml              # tag `<slug>-v<version>` 发布
   └─ contract.yml             # CI 契约校验
```

## 开发新插件

1. 复制 `templates/plugin` 到 `plugins/<slug>/`（或将模板作为独立仓库起点）。
2. 按模板 README 修改模块路径、`manifest.json` 的 `id/name/version/binaryName/permissions` 与 `cmd/<binary>/main.go`。
3. 在根目录 `leting-market.json` 登记插件元数据条目（`versions: []`，`repo` 必须为本仓库 `Mr-Joker-h/leting-plugins`），并参考私有插件仓库 `leting-plugins-private` 的图标风格设计 `plugins/<slug>/web/icon.svg`，再用 `python scripts/embed_icon.py --slug <slug>` 回填 `icon` data URI（规范见 `docs/PLUGIN_DEVELOPMENT.md` 第 3.1.1 节）。
4. 本地校验与测试：

```bash
cd sdk/go && go test ./... && go vet ./...
cd ../../templates/plugin && go test ./... && go vet ./...
cd ../.. && python scripts/validate.py --market leting-market.json --plugins-dir plugins --repo Mr-Joker-h/leting-plugins
```

5. 发布：先提交并推送 `main`，再依次推送互不冲突的 tag（同一时刻只发布一个插件，避免根索引并发写冲突）：

```bash
git tag <slug>-v<version>
git push origin <slug>-v<version>
```

发布工作流会自动测试、构建三平台包、创建 GitHub Release，并更新根目录 `leting-market.json`。

## 契约强制项（摘要）

- `manifest.json` 未知顶层字段必须以 `x-` 开头；`id` 匹配 `^[a-z0-9][a-z0-9._-]{2,63}$`；`version` 为 `x.y.z`；`apiVersion` 为 `1`。
- `permissions` 仅允许 `books.read/write`、`novels.read/write`、`authors.read/write`、`narrators.read/write`、`covers.write`、`classifications.read`、`config.own`、`ui.serve`；声明 iframe 槽位/页面必须带 `ui.serve`。
- `capabilities` 仅允许 `scraper`、`ai`、`notify`；跨插件能力名使用 `ai.assist`、`scraper.metadata`、`scraper.autoscrape`、`notify.channels`。
- 进程只绑定回环地址，stdout 只输出单行 ready JSON，日志写 stderr；所有 `/v1/*`、`/plugin/*` 路由校验插件 Bearer Token（常量时间比较）。
- 用户触发的宿主 Bridge 调用必须携带 `X-Leting-Acting-User-Id`，系统/后台调用不得携带；密钥字段使用 `format: "secret"` 且全链路脱敏。
- 市场索引每个条目的 `repo` 必须等于市场源仓库；资产 URL 必须是 `https://github.com/<repo>/releases/download/<tag>/<asset>`；平台仅支持 `linux/amd64`、`linux/arm64`、`windows/amd64`；资产 `size` 1B–100MB，`sha256` 为 64 位小写十六进制。
- 完整条款、RPC 契约、权限矩阵与安全检查清单见 `docs/PLUGIN_DEVELOPMENT.md`。

## 版本与 SDK 发布

- 插件发布 tag：`<slug>-v<version>`。
- SDK 发布 tag：`sdk/go/v<version>`（例如 `sdk/go/v0.1.0`）。
- SDK 线缆字段属于协议 `apiVersion: 1` 的一部分，破坏性变更必须提升 `apiVersion` 并同步宿主、契约与文档。
