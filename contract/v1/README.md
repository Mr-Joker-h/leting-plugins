# 乐听插件契约 v1（`contract/v1`）

本目录是机器可读的协议契约，与 `docs/PLUGIN_DEVELOPMENT.md` 及宿主实现保持一致：

- `manifest.schema.json`：插件清单 `manifest.json` 约束（`schemaVersion: 1`、插件 ID/版本/二进制名格式、权限枚举、能力枚举、UI 槽位与页面约束等）。
- `market-index.schema.json`：市场索引 `leting-market.json` 约束（每个插件 `repo` 必须等于市场源仓库；版本号语义化；资产仅支持 `linux/amd64`、`linux/arm64`、`windows/amd64`；资产 URL 必须指向来源仓库 Release；`sha256` 为 64 位小写十六进制；单资产 ≤100MB）。

线缆协议（插件进程 HTTP/JSON）：

- 握手：进程启动后 stdout 输出单行 `{"type":"ready","protocol":1,"id":"...","version":"...","port":N}`，日志必须写 stderr；
- 入站端点：`GET /v1/health`、`GET /v1/manifest`、`GET /v1/config`、`PUT /v1/config`、`POST /v1/events`、`POST /v1/migrate`、`POST /v1/rpc`、`POST /v1/shutdown`，全部要求 `Authorization: Bearer <LETING_PLUGIN_TOKEN>`；
- 代理路由：宿主将 `/api/plugins/<id>/proxy/<path>` 转发至插件 `/plugin/<path>`，注入 `X-Leting-Plugin-Id`、`X-Leting-User-Id`、`X-Leting-User-Role`、`X-Leting-User-Perms`、`X-Leting-Request-Id`，不转发 Cookie；
- 宿主 Bridge：`LETING_HOST_API_URL + /internal/host/v1`，Bearer `LETING_HOST_API_TOKEN`；用户触发调用携带 `X-Leting-Acting-User-Id`，系统/后台调用不得携带；
- 跨插件能力：`ai.assist`（`ai.test`、`ai.assist.classify`、`ai.assist.person`、`ai.assist.rankCandidates`）、`scraper.metadata`、`scraper.autoscrape`；刮削插件必需 RPC `scraper.providers.list` 与 `scraper.candidates.search`。

校验命令（无第三方依赖）：

```bash
python scripts/validate.py --manifest plugins/<slug>/manifest.json
python scripts/validate.py --market leting-market.json --plugins-dir plugins --repo owner/repo
```
