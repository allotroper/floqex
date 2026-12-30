package routes

import (
	"github.com/allotroper/floqex/api/app/http/controllers/admin"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/agent"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/app"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/attachments"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/dataset"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/external"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/mcp"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/meta"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/plaza"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/provider"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/skills"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/storage"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/workflow"
	"github.com/allotroper/floqex/api/app/http/controllers/api/v1/workspace"
	"github.com/allotroper/floqex/api/app/http/controllers/filepolicy"
	"github.com/allotroper/floqex/api/app/http/controllers/files"
	"github.com/allotroper/floqex/api/app/http/middlewares"
	"github.com/allotroper/floqex/api/app/models/harness"

	"github.com/gin-gonic/gin"
)

func RegisterAPIRoutes(r *gin.Engine) {

	registerAdminRoutes(r)
	v1 := r.Group("/v1")
	v1.GET("/meta/bootstrap", admin.Bootstrap)
	v1.Use(admin.RequirePublicSite)
	metaController := new(meta.MetaController)
	v1.GET("/meta/about", metaController.About)

	RegisterAuthRoutes(v1)
	external.RegisterAgents(v1)

	workflowRoutes := v1.Group("/workflows")
	{
		nodeObjectController := new(workflow.NodeObjectController)
		workflowRoutes.GET("/node-objects", nodeObjectController.Show)
	}

	providerRoutes := v1.Group("/providers")
	providerController := new(provider.ProviderController)
	{
		providerRoutes.GET("/plates/:base", providerController.ShowPlates)
	}

	plazaRoutes := v1.Group("/plaza/workspace/:workspace_id")
	plazaRoutes.Use(middlewares.AuthJWT(), middlewares.CheckWorkspaces())
	{
		plazaController := new(plaza.PlazaController)
		plazaRoutes.GET("/apps/released", plazaController.ShowReleasedApps)
		plazaRoutes.GET("/apps/:app_id/conversations/:conversation_id", plazaController.ShowConversation)
		plazaRoutes.GET("/apps/:app_id/conversations", plazaController.ShowConversations)
		plazaRoutes.GET("/apps/:app_id/workflows", agent.ManualWorkflows)
		plazaRoutes.POST("/apps/:app_id/run", plazaController.RunReleasedApp)
		plazaRoutes.POST("/apps/:app_id/runs", agent.Submit(harness.OriginPlaza))
	}

	workspaceRoutes := v1.Group("/workspace")
	{
		workspaceController := new(workspace.WorkspaceController)
		workspaceRoutes.POST("", middlewares.AuthJWT(), workspaceController.Store)
		workspaceRoutes.POST("/join", middlewares.AuthJWT(), workspaceController.JoinByCode)

		workspaceWithIdRoutes := workspaceRoutes.Group("/:workspace_id")
		workspaceWithIdRoutes.Use(middlewares.AuthJWT(), middlewares.CheckWorkspaces())

		external.RegisterKeys(workspaceWithIdRoutes)
		mcp.Register(workspaceWithIdRoutes)
		skills.Register(workspaceWithIdRoutes)
		workspaceWithIdRoutes.DELETE("/skills/:id/script-grants", agent.RevokeSkillScripts)
		workspaceWithIdRoutes.GET("/approvals", agent.Approvals)
		workspaceWithIdRoutes.POST("/approvals/:id/decisions", agent.Decide)

		workspaceWithIdRoutes.PUT("", workspaceController.Update)
		workspaceWithIdRoutes.DELETE("", workspaceController.Destroy)
		workspaceWithIdRoutes.GET("/invite-code", workspaceController.ShowInviteCode)
		workspaceWithIdRoutes.GET("/invite-records", workspaceController.ShowInviteRecords)
		workspaceWithIdRoutes.GET("/members", workspaceController.ShowMembers)
		workspaceWithIdRoutes.DELETE("/members/:user_id", workspaceController.RemoveMember)
		workspaceWithIdRoutes.POST("/leave", workspaceController.LeaveWorkspace)

		workspaceProviderRoutes := workspaceWithIdRoutes.Group("/providers")
		{
			workspaceProviderRoutes.GET("", providerController.Show)
			workspaceProviderRoutes.POST("", providerController.Store)
			workspaceProviderRoutes.PUT("/:provider_id", providerController.Update)
			workspaceProviderRoutes.DELETE("/:provider_id", providerController.Destroy)

			workspaceProviderRoutes.POST("/:provider_id/models", providerController.AddModel)
			workspaceProviderRoutes.PUT("/:provider_id/models/:model_id", providerController.UpdateModel)
			workspaceProviderRoutes.DELETE("/:provider_id/models/:model_id", providerController.RemoveModel)
			workspaceProviderRoutes.POST("/:provider_id/models/:model_id/test", providerController.TestConnection)
		}

		appRoutes := workspaceWithIdRoutes.Group("/apps")
		{
			appController := new(app.AppController)
			appRoutes.POST("/:app_id/attachments", attachments.Upload)
			appRoutes.POST("/:app_id/attachments/check-upload", attachments.CheckUpload)
			appRoutes.GET("/:app_id/attachments/:file_id/content", attachments.Preview)
			appRoutes.GET("", appController.Show)
			appRoutes.POST("", appController.Store)
			appRoutes.GET("/:app_id", appController.Detail)
			appRoutes.PUT("/:app_id", appController.Update)
			appRoutes.DELETE("/:app_id", appController.Destroy)
			appRoutes.GET("/:app_id/release", appController.ShowRelease)
			appRoutes.POST("/:app_id/release", appController.Release)
			appRoutes.GET("/:app_id/skill-grants", agent.ListSkillGrants)
			appRoutes.DELETE("/:app_id/skill-grants", agent.RevokeSkillGrant)
			appRoutes.GET("/:app_id/harness/draft", appController.GetHarnessDraft)
			appRoutes.GET("/:app_id/harness/workflows", agent.WorkflowCatalog)
			appRoutes.PUT("/:app_id/harness/draft", appController.SaveHarnessDraft)
			appRoutes.POST("/:app_id/harness/debug-runs", agent.Submit(harness.OriginDebug))
			appRoutes.GET("/:app_id/harness/submissions/:request_id", agent.FindSubmission)
			appRoutes.GET("/:app_id/runs/:run_id", agent.Snapshot)
			appRoutes.POST("/:app_id/runs/:run_id/events", agent.Events)
			appRoutes.POST("/:app_id/runs/:run_id/commands", agent.Control)

			appChatRoutes := appRoutes.Group("/:app_id/conversations")
			{
				appChatController := new(app.ConversationController)
				appChatRoutes.GET("", appChatController.Show)
				appChatRoutes.POST("", appChatController.Store)
				appChatRoutes.PUT("/:conversation_id", appChatController.Update)
				appChatRoutes.DELETE("/:conversation_id", appChatController.Destroy)
			}

			appWorkflowRoutes := appRoutes.Group("/:app_id/workflows")
			{
				appWorkflowDrawRoutes := appWorkflowRoutes.Group("/draws")
				{
					appWorkflowController := new(app.WorkflowController)
					appWorkflowDrawRoutes.GET("", appWorkflowController.Show)
					appWorkflowDrawRoutes.POST("", appWorkflowController.Store)
					appWorkflowDrawRoutes.POST("/run", appWorkflowController.Run)
					appWorkflowDrawRoutes.POST("/run/:run_id/stop", appWorkflowController.StopRun)
				}
			}

			appMemoryRoutes := appRoutes.Group("/:app_id/memories")
			{
				memoryController := new(app.MemoryController)
				appMemoryRoutes.GET("/config", memoryController.ShowConfig)
				appMemoryRoutes.GET("/libraries/:library_id/segments", memoryController.ListLibrarySegments)
				appMemoryRoutes.POST("/libraries/:library_id/segments", memoryController.StoreLibrarySegment)
				appMemoryRoutes.PUT("/libraries/:library_id/segments/:segment_id", memoryController.UpdateLibrarySegment)
				appMemoryRoutes.DELETE("/libraries/:library_id/segments/:segment_id", memoryController.DestroyLibrarySegment)
				appMemoryRoutes.GET("/libraries/:library_id", memoryController.ShowLibrary)
				appMemoryRoutes.GET("/libraries", memoryController.ListLibraries)
				appMemoryRoutes.PUT("/embedding-model", memoryController.UpdateEmbeddingModel)
			}
		}

		datasetRoutes := workspaceWithIdRoutes.Group("/datasets")
		{
			datasetController := new(dataset.DatasetController)
			datasetRoutes.GET("", datasetController.Show)
			datasetRoutes.POST("/custom-store", datasetController.CustomStore)
			datasetRoutes.POST("/default-store", datasetController.DefaultStore)
			datasetRoutes.POST("/image-store", datasetController.ImageStore)
			datasetRoutes.GET("/:dataset_id", datasetController.Get)
			datasetRoutes.POST("/:dataset_id/image-hit-testing", datasetController.ImageHitTesting)
			datasetRoutes.GET("/:dataset_id/images", datasetController.ListImages)
			datasetRoutes.POST("/:dataset_id/images", datasetController.AddImage)
			datasetRoutes.GET("/:dataset_id/images/:image_id/content", datasetController.ImageContent)
			datasetRoutes.PUT("/:dataset_id/images/:image_id/status", datasetController.SetImageEnabled)
			datasetRoutes.POST("/:dataset_id/images/:image_id/retry", datasetController.RetryImage)
			datasetRoutes.DELETE("/:dataset_id/images/:image_id", datasetController.DeleteImage)
			datasetRoutes.PUT("/:dataset_id", datasetController.Update)
			datasetRoutes.DELETE("/:dataset_id", datasetController.Destroy)
			datasetRoutes.POST("/index-preview", datasetController.IndexPreview)
			datasetRoutes.GET("/:dataset_id/process-rule", datasetController.ShowProcessRule)
			datasetRoutes.PUT("/:dataset_id/process-rule", datasetController.UpdateProcessRule)
			datasetRoutes.POST("/:dataset_id/hit-testing", datasetController.HitTesting)

			documentRoutes := datasetRoutes.Group("/:dataset_id/documents")
			{
				documentController := new(dataset.DocumentController)
				documentRoutes.GET("", documentController.Show)
				documentRoutes.POST("", documentController.Store)
				documentRoutes.PUT("/:document_id/name", documentController.UpdateName)
				documentRoutes.PUT("/:document_id/status", documentController.UpdateStatus)
				documentRoutes.DELETE("/:document_id", documentController.Destroy)

				segmentsRoutes := documentRoutes.Group("/:document_id/segments")
				{
					segmentsController := new(dataset.SegmentController)
					segmentsRoutes.GET("", segmentsController.Show)
					segmentsRoutes.POST("", segmentsController.Store)
					segmentsRoutes.PUT("/:segment_id", segmentsController.Update)
					segmentsRoutes.DELETE("/:segment_id", segmentsController.Destroy)
				}
			}
		}

		storageRoutes := workspaceWithIdRoutes.Group("/storage")
		{
			storageController := new(storage.StorageController)
			storageRoutes.POST("/check-upload", storageController.CheckUpload)
			storageRoutes.POST("/upload-chunk", storageController.UploadChunk)
			storageRoutes.GET("/settings", filepolicy.Workspace)
			storageRoutes.PUT("/settings", filepolicy.SaveWorkspace)
			files.RegisterWorkspace(storageRoutes)
		}
	}

}
