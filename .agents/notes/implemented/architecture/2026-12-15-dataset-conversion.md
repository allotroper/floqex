# Agent Note: 知识库预览取样与完整索引的转换边界

Status: implemented

## Problem

预览在 API 中分段，异步索引在微服务中分段。每次仅展示 10 段，先解析全文再切分会拖慢首次预览，也会在修改规则时重复计算。原始文件还要保留，便于核对来源。

## Decision

[PrepareUpload](../../../../api/app/services/dataset/upload.go) 先按工作空间、上传人、文件类型和完成状态取原件。PDF、图片、PPTX、XLSX 由 API 请求内网 Docling，旧 DOC 在 API 运行 Antiword。转换成功后在原路径旁保存带上传记录 ID 和版本号的 Markdown。[索引派发](../../../../api/app/services/dataset/document.go)只使用完整转换结果或可直接解析的原件，文档名称和来源 ID 仍指向原件。

[分段预览](../../../../api/app/services/dataset/process.go)每次先检查上传归属和完成状态。文本及已生成的完整 Markdown 从 16 KiB 逐步扩读至最多 256 KiB，DOCX 只取文字前缀，跳过媒体。没有完整转换结果的 PDF、PPTX、XLSX 请求 Docling 的前 5 页、幻灯片或工作表，单独缓存取样文本。图片和旧 DOC 复用完整转换。分段器读到第 11 个有效段即可确认前 10 段的边界。接口的 `total` 表示返回段数，`truncated=true` 时全文段数未知。旧客户端会将返回段数显示为总数，部署时应同时更新前台。

[API 缓存](../../../../api/app/services/dataset/preview_cache.go)按工作空间、用户、上传记录及文件版本区分文本，按规范化规则和索引方式区分分段结果。Redis 保留 10 分钟，进程内合并并发请求。前台只在当前表单内存放最近 5 组规则，切换用户、空间或文件即清空。

## Alternatives considered

在 Go 中分别维护版面、表格、扫描件和不同办公格式的解析器会增加模型部署和格式兼容成本。让消费者自行转换能缩短提交等待，但预览仍需同步转换。直接将转换文本塞进队列会放大消息并增加正文暴露风险。

## Consequences

分页预览仍需向 Docling 传输完整原件，单张大表也可能耗时。预览末段可能受取样边界影响，取样不能证明全文可成功解析。提交时重新处理分页文件的全文，预览缓存绝不写入完整 Markdown 路径。存储桶中会多出派生文件，备份和删除策略必须考虑两份对象。转换参数或输出语义变化时更新派生路径版本，确保在途作业仍可取到旧对象。转换结果走已有文本向量和关键词检索，图片语义向量需要单独设计索引与查询协议。

## Verification

`TestDatasetImport` 覆盖先预览再入队、直接追加、转换部分失败后的重试、写入回滚和快速回调。`TestDoclingContract` 检查请求格式及空内容、错误、取消和重定向。`TestConvertedTableSplit` 在两个模块中检查长表格分段。`TestPreviewRangesAndCache`、`TestPreviewPageIsolation`、`TestPreviewCancellation` 验证按需读取、缓存隔离、取消和全文转换。`TestPreviewDocx`、`TestPreviewSegments`、`TestPreviewStopsEarly` 检查 ZIP 读取和有效段早停。独立 MinIO 和 Redis 联调使用 20 MiB Markdown，第一次读取 16 KiB，相同请求第二次未读取对象。Docling 实测 7 页 PDF、7 张幻灯片、7 个工作表，取样各返回前 5 个编号，完整转换均保留全部 7 个编号。
