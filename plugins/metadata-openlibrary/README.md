# Open Library 元数据插件（com.leting.metadata.openlibrary）

乐听首方公开元数据插件：仅调用 **Open Library（Internet Archive）官方 API**，提供图书/小说与作者元数据候选，不抓取网页。

- 插件 ID：`com.leting.metadata.openlibrary`
- 二进制名：`leting-plugin-metadata-openlibrary`
- 版本：`1.0.0`（插件协议 `apiVersion: 1`，最低宿主 `0.1.1`）
- 支持类型：`book`、`novel`、`author`
- 官方接口：
  - `GET https://openlibrary.org/search.json`（`title`、`author`、`fields`、`limit=10`）
  - `GET https://openlibrary.org/works/{id}.json`（最多补全 3 条简介/主题）
  - `GET https://openlibrary.org/search/authors.json`、`GET https://openlibrary.org/authors/{id}.json`（最多补全 4 条作者简介/头像）
  - 封面/头像：`https://covers.openlibrary.org/...`
- 使用说明：<https://openlibrary.org/developers/api>

## 配置

| 字段 | 类型 | 说明 |
|---|---|---|
| `contactEmail` | string，可选 | Open Library 无 API Key；此字段仅附加到 `User-Agent` 联系信息 |
| `proxy` | string，可选 | 出站代理：`http://`、`https://`、`socks5://`、`socks5h://` |
| `timeoutSeconds` | integer | 单次请求超时，1–120 秒，默认 10 |

## 合规与限流

- 低量使用官方 JSON API，带 `LeTing/<版本>` 与联系邮箱的 `User-Agent`；
- 单次搜索最多 10 条，详情补全有上限，单条详情失败自动降级不影响主结果；
- 不使用 Cookie，不抓取 HTML 页面；批量数据请使用官方 dumps，而不是本插件。

## 开发

```bash
cd F:\leting-plugins
go test ./plugins/metadata-openlibrary/... ./internal/officialplugin/...
go vet ./...
```
