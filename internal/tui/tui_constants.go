package tui

const (
	dashboardModelMainX   = 23
	dashboardModelEmbedX  = 33
	dashboardModelRerankX = 49

	wizardRuntimeLlamaX   = 24
	wizardRoleMainX       = 18
	wizardRoleEmbeddingX  = 25
	wizardRoleRerankingX  = 37
	wizardStartX          = 6
	setupBackendFirstLine = 3
)

type WorkspaceID string

const (
	WorkspaceDashboard WorkspaceID = "dashboard"
	WorkspaceInstall   WorkspaceID = "install"
	WorkspaceChat      WorkspaceID = "chat"
	WorkspaceRunners   WorkspaceID = "runners"
	WorkspaceLaunch    WorkspaceID = "wizard"
	WorkspaceSetup     WorkspaceID = "setup"
	WorkspaceBenchmark WorkspaceID = "benchmark"
)

const (
	appDashboard = string(WorkspaceDashboard)
	appInstall   = string(WorkspaceInstall)
	appLaunch    = string(WorkspaceLaunch)
	appSetup     = string(WorkspaceSetup)
	appRunners   = string(WorkspaceRunners)
	appChats     = string(WorkspaceChat)
	appBenchmark = string(WorkspaceBenchmark)
)
