# Google Books 元数据插件（com.leting.metadata.googlebooks）

乐听首方公开元数据插件：仅调用 **Google Books 官方 Books API v1**，提供图书/小说元数据候选，不抓取网页。

- 插件 ID：`com.leting.metadata.googlebooks`
- 二进制名：`leting-plugin-metadata-googlebooks`
- 版本：`1.0.0`（插件协议 `apiVersion: 1`，最低宿主 `0.1.1`）
- 支持类型：`book`、`novel`
- 官方接口：`GET https://www.googleapis.com/books/v1/volumes`
- 使用条款：<https://developers.google.com/books/docs/v1/using>

## 配置

| 字段 | 类型 | 说明 |
|---|---|---|
| `googleBooksApiKey` | secret，可选 | Google Cloud 启用的 Books API Key；用于提高配额，留空时匿名调用 |
| `proxy` | string，可选 | 出站代理：`http://`、`https://`、`socks5://`、`socks5h://` |
| `timeoutSeconds` | integer | 单次请求超时，1–120 秒，默认 10 |

密钥保存后仅显示是否已配置与末 4 位；留空保存不修改，显式清除（`null`/宿主完整推送省略）才清除。

## 行为

- 查询：`q=intitle:"书名"[ inauthor:"作者"]`，`maxResults=10`、`printType=books`、`orderBy=relevance`；
- 候选映射：`title`、`authors`、`description`、`categories`、`canonicalVolumeLink/infoLink`、`imageLinks`（优先大图并升级为 https）；
- 429/403 返回可操作提示（稍后重试或配置 `googleBooksApiKey`）；
- 结果最多 10 条，统一由共享运行时去空、去重、截断并规范 URL。

## 开发

```bash
cd F:\leting-plugins
go test ./plugins/metadata-googlebooks/... ./internal/officialplugin/...
go vet ./...
```
