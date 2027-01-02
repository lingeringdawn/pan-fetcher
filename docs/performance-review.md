# 性能梳理与优化报告

> 范围：pan-fetcher 全仓库（约 3.2 万行 Go，server 约 1.1 万行、jackett 约 2.6 千行、p115 约 1.4 千行等）。
> 方法：静态梳理关键路径（HTTP 请求处理、搜索扇出与结果处理、订阅调度与入库、持久化写入、模板渲染），统一用 Go benchmark 在同一台 Linux 4 核测试机上做优化前后对比；新增的基准与回归测试已随仓库提交，可随时复跑。

## 1. 优化前后基准

复跑命令：

```bash
go test ./server/ -run '^$' -bench 'BenchmarkBuildSearchFacets|BenchmarkApplyKeywordFilter|BenchmarkApplyTitleFilter|BenchmarkLoadWebSettings|BenchmarkHandleSearchE2E' -benchmem
go test ./media/  -run '^$' -bench 'BenchmarkParseTitle' -benchmem
```

| 基准（Linux 4 核） | 优化前 | 优化后 | 变化 |
| --- | --- | --- | --- |
| `buildAllTagsList` + `buildAllGroupsList`（500 条结果） | 13.4 ms / 18.5 MB / 221,264 allocs | 1.90 ms / 628 KB / 13,740 allocs | **快 7.0×，分配 -96.6%** |
| `handleSearch` 端到端（60 条，1 索引器，含模板渲染） | 3.03 ms / 2.58 MB / 28,792 allocs | 1.53 ms / 0.84 MB / 9,061 allocs | **快 2.0×，分配 -67%** |
| `loadWebSettings`（单次调用） | 2.89 µs / 1,163 B / 8 allocs | 0.57 µs / 336 B / 3 allocs | **快 5.1×** |
| `applyTitleFilter`（500 条） | 394 µs / 234 KB / 1,004 allocs | 288 µs / 175 KB / 504 allocs | 快 1.37×，分配减半 |
| `applyKeywordFilter`（500 条、2 组多选） | 312 µs / 198 KB / 1,346 allocs | 275 µs / 174 KB / 516 allocs | 快 1.13×，分配 -62% |
| `media.ParseTitle`（典型番剧标题） | 96.8 µs / 70.9 KB / 394 allocs | 67.2 µs / 6.2 KB / 52 allocs | **快 1.44×，分配 -91%** |

`handleSearch` 端到端的其余耗时主要来自模板渲染（约 1 ms）和 HTTP 往返（基准中为回环地址）。

## 2. 已实施的优化

### 2.1 搜索筛选分面（标签 / 字幕组）——收益最大

**问题**：`server/server.go` 中 `buildAllTagsList / buildAllGroupsList / buildAllTagsJSON / buildAllGroupsJSON` 每次调用都 `regexp.MustCompile`，并且 `buildAllTagsList` 还在「每个标签」的循环里现场编译两条数字标签正则。一次 500 条结果的搜索要现场编译上万次正则，产生 18.5 MB 垃圾；而标签和字幕组又各自完整遍历、规范化了一遍同一批标题。`handleSearch` 还每个请求都会编译一次首括号分组正则。

**改动**：
- 全部正则提升为包级变量（`searchTagRe`、`searchGroupRe`、`searchEpRangeRe`、`searchYearTagRe`）。
- 新增 `collectSearchFacets(results)`：一次遍历同时产出标签与字幕组，沿用原有的规范化（`DBD制作组→DBD-Raws`、`桜都字幕組→桜都字幕组`）、噪声过滤、大小写不敏感去重和先后顺序。
- `handleSearch` 改用 `collectSearchFacets` 与包级 `searchGroupRe`，不再每个请求编译正则。
- 旧函数保留为薄封装，避免外部/测试引用失效。

### 2.2 关键词与标题过滤

- `applyKeywordFilter`：关键词组与备选项的小写形式预先计算一次；原先对每条结果、每个标签都重新 `strings.ToLower` 分配字符串。
- `normalizeForMatch`：单遍 `unicode.ToLower` 归一化，去掉先 `strings.ToLower` 再建 Builder 的中间副本。

### 2.3 媒体标题解析

`media/title.go` 的 `ParseTitle` 路径中，`cleanShowTitle` 每次调用构建并编译 4 条正则、`parseAnime` 与 `isAnime` 各再编译 1 条，共 6 次正则编译/条。全部改为包级变量（`cleanShowTitleRes` 等），单次解析分配从 70.9 KB 降到 6.2 KB。

### 2.4 设置读取缓存

`loadWebSettings()` 原先每次调用都 `os.ReadFile` + `json.Unmarshal`，且每个页面请求通常调用 2 次以上（`pageData`、处理器自身、辅助逻辑）。现改为按「路径 + 文件大小 + mtime」校验的内存缓存：文件未变时零 I/O，外部改写后自动失效，`saveWebSettings` 写入后立即刷新缓存；并发访问由互斥锁保护（`-race` 通过）。

### 2.5 TMDB 并行请求

- 发现页搜索（`SearchAll`）、热门推荐（`TrendingPage`）以及带筛选/排序/年份的发现（`handleTMDBTrending` 的 Discover 分支）中，「电影」与「剧集」是两个独立的上游请求，原先串行执行。现在并发发出，首屏等待由两次往返降为一次。
- 错误语义保持不变：电影失败整体失败；剧集失败且不是 Key 被拒时保留电影部分结果；Key 被拒（401/403）返回 key error。新增测试用「两个请求都到达才放行」的屏障来证明并发，不依赖脆弱的耗时阈值。

### 2.6 Jackett 连接复用、并发安全与刷新节流

- **连接池**：`jackett/client.go` 默认使用 `http.DefaultTransport`（每主机仅保留 2 条空闲连接）。搜索会同时请求多个索引器，订阅也会周期性轮询 Torznab，突发后连接立刻被关闭、下次重新 TCP/TLS 握手。现在使用调优后的 Transport（`MaxIdleConnsPerHost=32`、`MaxIdleConns=100`、`IdleConnTimeout=90s`）；`SetProxy("")` 也恢复调优 Transport 而不是退回默认值。
- **数据竞争**：`Login` 在运行时写 `client.Jar`，而其他 goroutine 已经在使用该 client。改为 `init()` 中一次性安装共享 jar。
- **索引器缓存锁**：`handleSearch` 读取 `s.jackettCache` 未持有 `jackettCacheMu`，与后台刷新存在竞争；现加锁复制后再遍历。`handleIndexers` 也不再把共享切片直接交给模板数据。
- **后台刷新节流**：`handleIndexers` 原先每次打开页面都 `go s.refreshJackettCache()` 触发一次 Jackett 列表请求。现在 10 秒 TTL + 单飞（同一时刻至多一个刷新在飞）；失败尝试同样计入 TTL，避免 Jackett 不可用时每次刷新页面都重试。

### 2.7 订阅调度与 SQLite 写入

- `p115.ProcessRSSFeed`：`Dedup.Save()`（序列化整份去重缓存并写盘）原先在**每个分块**后调用一次；现在整轮结束保存一次，提前失败时也会把已提交分块落盘。
- `p115.addCloudTasks` 原先每个分块都 `SaveMagnetItems(filterdItems)`（保存全量列表），分块数 > 1 时会把前面分块再次插入造成重复记录；现在只保存刚提交的分块。
- 两处分块循环的「是否还有下一块」判断由 `i != len(items)/chunkSize`（在非整除时会多睡一次或漏睡）改为 `i < len(chunks)-1`。
- `store.SaveMagnetItems`：逐条 `Exec`（每条一个隐式事务/fsync）改为单事务 + 预编译语句批量插入。

## 3. 梳理中发现、暂未改动（建议后续按需处理）

按预期收益/风险排序：

1. **可观测性文件的高频整文件重写**：`indexerHealth.Record`（每个索引器每次搜索一次 `indexer-health.json` 写盘）与 `runtimeIssues.Raise/Resolve`（`issues.json`）都在缓存互斥锁内用 `json.MarshalIndent` + `os.WriteFile` 重写整个文件。一次搜索 N 个索引器最多触发 N 次写盘。建议改为「内存更新 + 批量/去抖落盘（如 500ms 或每次搜索结束统一一次）」，并使用临时文件+重命名保证原子性。预估每次搜索节省 0.2–1 ms（视索引器数量与磁盘而定），收益小于本次已做的分面优化，但仍是剩余项里最明确的。
2. **TMDB 客户端缓存无上限**：`TMDBClient.cache`（`sync.Map`）只增不减，长期运行会缓慢累积（Key 对应的搜索结果）。建议加 TTL 或容量上限（LRU/定期清理），并注意 `BestMatch` 会为每个订阅×每条资源触发查询（缓存命中后无网络请求）。
3. **Jackett 扇出并发无上限**：`searchJackettSelected` 对每个选中的索引器起一个 goroutine。用户激活很多索引器时，会瞬间向本机 Jackett 发大量请求，可能拖慢 Jackett 自身。可加信号量（例如同时 6–8 个），在延迟与 Jackett 负载间取平衡；属于行为取舍，本次未改。
4. **前端 `saveSearchState`**：`renderSearchView` 每次渲染（翻页、排序、筛选）都将完整结果集 `JSON.stringify` 写入 `sessionStorage`。结果集很大（上千条）时会有几毫秒级主线程开销并占用会话存储配额。可改为仅在数据变更时保存、或做 200ms 防抖。
5. **遗留 `subscribe` 匹配路径**：`p115.ProcessRssWithSubscriptions` 目前未被 server 调用，其内部对每条资源调用 `engine.Match` 都会 `ListSubscriptions()`，`subscribe.matchScore` 还会在订阅循环内调用 `TMDBClient.BestMatch`。若重新启用，建议每次运行只查一次订阅列表并把 TMDB 匹配结果按标题缓存。
6. **其他次要项**：`rsssite.GetFeed` 每次新建 `gofeed.NewParser()`；`request` 包按 host 的 HTTP 客户端未调空闲连接池参数；`/search` 每次请求仍需完整执行一次大模板（约 1 ms，远小于上游网络耗时）。这些暂不值得为性能增加复杂度。

> 说明：本节记录第一轮梳理时的状态；第 1–5 项已在 v2.0.50 的安全与性能加固中处理，第 6 项中的 `gofeed` Parser 复用与 `request` 连接池参数也在该版本处理（见 `docs/security-performance-audit.md`）。

## 4. 回归验证

- 新增基准：`server/perf_bench_test.go`（分面、关键词过滤、标题过滤、设置读取、`handleSearch` 端到端）与 `media/perf_bench_test.go`（`ParseTitle`）。
- 新增回归测试：`media/tmdb_fanout_test.go`（并行与错误语义）、`server/perf_cache_test.go`（设置缓存、分面规则、关键词过滤、payload 嵌入、并发访问）、`store/store_test.go`（批量事务写入）、`jackett/client_test.go`（Transport 连接池与代理设置）。
- `go test ./...` 全量通过；`go test -race ./server ./media ./jackett ./p115 ./store` 通过。

## 5. 第二轮性能优化（v2.0.51，2027-01-02）

> 基线：v2.0.50（提交 `c511e79`）。方法：同一台 InstaBox Linux 虚拟机（Debian 13、4 vCPU / 8 GiB、Go 1.27.1）上，用归档的基线源码与 v2.0.51 优化后源码分别运行相同基准（`-benchmem -count=3 -benchtime=1s`），表格中位数取三次运行的中位值。

| 基准 | v2.0.50 基线 | 优化后 | 变化 |
| --- | --- | --- | --- |
| `BenchmarkBuildSearchFacets`（500 条结果，标签+字幕组两次遍历） | 1.855 ms / 628 KB / 13,740 allocs | 0.642 ms / 35.9 KB / 2,738 allocs | **快 2.9×，分配 -94.3%，次数 -80.1%** |
| `BenchmarkHandleSearchE2E`（60 条结果，1 个假 Jackett，含模板渲染） | 1.345 ms / 1.045 MB / 9,115 allocs | 1.131 ms / 0.819 MB / 5,959 allocs | **快 15.9%，分配 -21.6%，次数 -34.6%** |
| Torznab 60 条 RSS 解析（`BenchmarkDecodeTorznab` 对 `encoding/xml.Unmarshal`） | 0.442 ms / 247.8 KB / 6,284 allocs | 0.268 ms / 142.6 KB / 3,749 allocs | **快 39.4%，分配 -42.5%，次数 -40.3%** |
| `BenchmarkBuildSearchPayloadJSON`（60 条结果的新增基准） | — | 32.4 µs / 22.3 KB / 3 allocs | 用于跟踪后续回归 |
| `BenchmarkApplyKeywordFilter` | 268.0 µs / 173.6 KB / 516 allocs | 250.5 µs / 173.6 KB / 516 allocs | 基本持平（波动范围内） |
| `BenchmarkApplyTitleFilter` | 280.5 µs / 175.2 KB / 504 allocs | 275.6 µs / 175.2 KB / 504 allocs | 基本持平 |
| `BenchmarkLoadWebSettings` | 523 ns / 336 B / 3 allocs | 549 ns / 336 B / 3 allocs | 基本持平（噪声） |

`BenchmarkHandleSearchE2E` 使用进程内 `httptest` 假 Jackett，测的是服务端 CPU 与分配，不包含真实上游的网络等待；模板渲染仍约占搜索处理器 CPU 的 15–18%。

### 5.1 本轮改动

- **分面扫描去正则**：`collectSearchFacets` 改用 `bracketContentAt` 按 rune 扫描 `[]` / `【】` 标签（1–40 rune、嵌套括号、失败后从下一个 rune 重试等语义与原 `searchTagRe` 一致），字幕组派生也走同一扫描器。新增 `TestCollectSearchFacetsMatchesRegexReference`，用 30+ 个边界标题与原正则实现逐项对比。
- **流式 Torznab 解析**：新增 `jackett/torznab.go`，用 `xml.Decoder.RawToken` 直接填充原有 RSS 结构，不再 `io.ReadAll` 整包后 `xml.Unmarshal`，省掉反射路径和每元素的命名空间解析。保留 HTTP 200 `<error>` 的 100/字典消息、`jackett read:` / `jackett xml:` 错误前缀、16 MB 上限、截断检测和压缩包尾部超限检查；`checkTorznabBody` 仍供 caps/indexers 接口使用。新增流式与原 `xml.Unmarshal` 的等价性测试、重复元素、错误文档、截断、超限、读错误和输入缓冲区隔离测试。
- **搜索 payload 编码**：`buildSearchPayloadJSON` 使用 `sync.Pool` 复用 `bytes.Buffer` + `json.Encoder`（默认仍做 HTML 转义），去掉对整段 JSON 的三次 `ReplaceAll` 扫描，并去掉了 `json.Marshal` 的 2–3 倍扩容分配；每个 60 条结果 payload 约 3 次分配、22 KB。
- **结果整理**：去重键从 `"前缀+字符串"` 改为结构体 map key，避免每条结果分配一个 key；Jackett 日期在搜索路径只解析一次（原逻辑在 `parse` 与 `formatJackettDate` 中各解析一次，且旧格式列表第三项与 RFC1123Z 完全相同）；`formatSize` 用 `strconv` 替代 `fmt.Sprintf`。
- **RSS 获取**：`rsssite.GetFeed` 从 `request.Get`（整包转 string）改为 `GetByte` + `bytes.NewReader` 解析，省去每次订阅轮询的一份整包字符串复制。
- **去重缓存落盘**：`SetTorrentHash` / `SetTorrentError` 改为 400 ms 去抖写盘（与可观测性文件相同的模式），由 `Save()`、`Flush()` 与 `Server.Shutdown()` 刷写；原先解析每个 torrent 链接都会在持有缓存锁时重写整份 `dedup-cache.json`。`Has` / `Add` / `SetDisplayName` 的 magnet 解析移到锁外。
- **基准与测试**：新增 `BenchmarkBuildSearchPayloadJSON`、`BenchmarkDecodeTorznab`、`BenchmarkXMLUnmarshalTorznabReference`；测试夹具 `newNameTestDedup` 在清理时 `Flush()`，避免去抖定时器在临时目录删除后写盘。

### 5.2 仍可继续的方向（本轮未改）

1. **模板渲染**：`html/template` 每个请求仍会为大量动态表达式通过 `fmt.Fprint` 分配接口值，并完整输出约 200–300 KB 的页面（含内嵌 JSON）。进一步优化需要拆分静态页面块、把 payload 从模板动作改为流式注入，或启用响应压缩（需同时评估 e2-micro 的 CPU 成本与 `Vary: Accept-Encoding` 等缓存语义），改动面和回归风险都高于本轮。
2. **XML token 化**：`encoding/xml.Decoder.RawToken` 仍是搜索解析的最大单项成本（约 50% 的解析 CPU）。若未来需要进一步压榨，可在补充更全面的 CDATA/实体/属性测试后，再评估专用字节扫描器；本轮优先保留标准库的正确性。
3. **其他次要项**：`loadSavedSearches` 每次搜索仍读一次小文件；`formatJackettDate` 对异常日期仍有回退解析；`/search` 大模板的 `html/template` 接口装箱分配属于框架成本。

验证：Linux 上 `go test -count=1 ./...` 与 `go test -race -count=1 ./...` 全部通过。
