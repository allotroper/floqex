package exceptions

import "errors"

var (
	ErrInvalidArgument = errors.New("参数无效")
	ErrUnexcepted      = errors.New("操作异常")

	ErrUserPhoneExists = errors.New("手机号已存在")
	ErrUserEmailExists = errors.New("邮箱已存在")
	ErrUserNotFound    = errors.New("用户不存在")

	ErrAppNotFound             = errors.New("应用不存在")
	ErrInvalidWorkflowTemplate = errors.New("请选择有效的工作流模板")
	ErrInvalidHarnessTemplate  = errors.New("请选择有效的 Harness 模板")

	ErrMemoryLibraryNotFound = errors.New("记忆库不存在")

	ErrMemorySegmentNotFound = errors.New("记忆分段不存在")

	ErrProviderNotFound = errors.New("模型资源提供者不存在")

	ErrProviderModelNotFound      = errors.New("模型资源不存在")
	ErrProviderModelAlreadyExists = errors.New("模型资源已存在")

	ErrCoreDatasetNotFound                     = errors.New("数据集不存在")
	ErrCoreDatasetSettingNotReady              = errors.New("需设置数据集配置")
	ErrCoreDatasetIndexingMethodCantBeDegraded = errors.New("索引方法不能降级")
	ErrCoreDatasetEmbeddingModelTypeInvalid    = errors.New("embedding模型类型无效")
	ErrCoreDatasetProcessRuleInvalid           = errors.New("索引规则无效")
	ErrCoreDatasetProcessRuleNotFound          = errors.New("索引规则不存在")
	ErrCoreDatasetCollectionNotReady           = errors.New("数据集未就绪")

	ErrCoreDatasetSegmentNotFound           = errors.New("分段不存在")
	ErrCoreDatasetSegmentNotReady           = errors.New("分段未就绪")
	ErrCoreDatasetSegmentNotReadyCantBeEdit = errors.New("分段未就绪，不能编辑")

	ErrCoreDatasetDocumentNotFound = errors.New("文档不存在")
	ErrCoreDatasetDocumentNotReady = errors.New("文档未就绪")
	ErrCoreCacheEmbeddingNotFound  = errors.New("向量缓存不存在")

	ErrCoreUploadStorageNotReady = errors.New("源文件未找到或未就绪")
)
