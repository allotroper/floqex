# Agent Note: 知识库预览和索引复用转换文本

Status: implemented

## Problem

预览在 API 中分段，异步索引在微服务中分段。两端各跑一次 OCR 会重复占用模型资源，产生不同结果时也难以判断用户预览了哪一版文字。原始文件还要保留，便于核对来源。

## Decision

[PrepareUpload](../../../../api/app/services/dataset/upload.go) 先按工作空间、上传人、文件类型和完成状态取原件。PDF、图片、PPTX、XLSX 由 API 请求内网 Docling，旧 DOC 在 API 运行 Antiword。转换成功后在原路径旁保存带上传记录 ID 和版本号的 Markdown。预览和[索引派发](../../../../api/app/services/dataset/document.go)均引用这个对象，文档名称和来源 ID 仍指向原件。分段规则作用在转换完成之后。TXT、Markdown、CSV 和 DOCX 使用原有文本或 Word 读取路径。

## Alternatives considered

在 Go 中分别维护版面、表格、扫描件和不同办公格式的解析器会增加模型部署和格式兼容成本。让消费者自行转换能缩短提交等待，但预览仍需同步转换。直接将转换文本塞进队列会放大消息并增加正文暴露风险。

## Consequences

首次预览或首次提交需要等待解析。存储桶中会多出派生文件，备份和删除策略必须考虑两份对象。转换参数或输出语义变化时更新派生路径版本，确保在途作业仍可取到旧对象。转换结果走已有文本向量和关键词检索，图片语义向量需要单独设计索引与查询协议。

## Verification

`TestDatasetImport` 覆盖先预览再入队、直接追加、转换部分失败后的重试、写入回滚和快速回调。`TestDoclingContract` 检查请求格式及空内容、错误、取消和重定向。`TestConvertedTableSplit` 在两个模块中检查长表格分段。真实 OCR 样本验收需另行启动 Docling，使用含独特编号的扫描件核对预览与最终命中。
