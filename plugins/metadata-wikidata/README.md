# Wikidata 人物元数据插件（com.leting.metadata.wikidata）

乐听首方公开元数据插件：仅调用 **Wikidata 官方 Action API** 与 **Wikimedia 官方 Wikipedia REST API**，提供作者/演播者简介与头像候选，不抓取网页。

- 插件 ID：`com.leting.metadata.wikidata`
- 二进制名：`leting-plugin-metadata-wikidata`
- 版本：`1.0.0`（插件协议 `apiVersion: 1`，最低宿主 `0.1.1`）
- 支持类型：`author`、`narrator`
- 官方接口：
  - `GET https://www.wikidata.org/w/api.php?action=wbsearchentities...`
  - `GET https://www.wikidata.org/w/api.php?action=wbgetentities...`
  - `GET https://{zh,en}.wikipedia.org/api/rest_v1/page/summary/{title}`（最多补全 5 条）
- 使用政策：<https://foundation.wikimedia.org/wiki/Policy:User-Agent_policy>

## 配置

| 字段 | 类型 | 说明 |
|---|---|---|
| `contactEmail` | string，可选 | Wikimedia 无 API Key；此字段用于 `User-Agent` 联系信息 |
| `proxy` | string，可选 | 出站代理：`http://`、`https://`、`socks5://`、`socks5h://` |
| `timeoutSeconds` | integer | 单次请求超时，1–120 秒，默认 10 |

## 行为

- 先按中文搜索实体（无结果时回退英文），最多取 8 个实体批量拉取详情；
- P31 为人类（Q5）的实体优先排序；
- 优先取 `zhwiki`/`enwiki` sitelink 调用 Wikipedia REST 摘要补全简介与缩略图，摘要失败降级为 Wikidata 描述；
- 候选 `sourceUrl` 指向实际使用的维基百科页面或 Wikidata 实体页；
- 数据来自 Wikidata/Wikipedia 社区贡献，适用 CC0 / CC BY-SA 署名要求；429/503 提示稍后重试。

## 开发

```bash
cd F:\leting-plugins
go test ./plugins/metadata-wikidata/... ./internal/officialplugin/...
go vet ./...
```
