#!/usr/bin/env python3
"""Migrate TUI non-test .go files from forbidden imports to tuitypes."""
import os, sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
TUI_DIR = os.path.join(ROOT, "internal", "tui")

# (old, new) - longest first, comprehensive
REPL = [
    # ─── control ───
    ("control.RuntimeController", "tuitypes.RuntimeController"),
    ("control.RunnerController", "tuitypes.RunnerController"),
    ("control.RuntimeInstaller", "tuitypes.RuntimeInstaller"),
    ("control.BackendProber", "tuitypes.BackendProber"),
    ("control.Operations", "tuitypes.Operations"),
    ("control.BackendOverrides", "tuitypes.BackendOverrides"),
    ("control.MaintenanceService", "tuitypes.MaintenanceService"),
    ("control.LogSource", "tuitypes.LogSource"),
    ("control.Operation", "tuitypes.Operation"),
    ("control.OperationRequest", "tuitypes.OperationRequest"),
    ("control.OperationResult", "tuitypes.OperationResult"),
    ("control.OperationsOptions", "tuitypes.OperationsOptions"),
    ("control.RunnerSnapshot", "tuitypes.RunnerSnapshot"),
    ("control.RunnerSnapshotResponse", "tuitypes.RunnerSnapshotResponse"),
    ("control.RunnerSpec", "tuitypes.RunnerSpec"),
    ("control.RunnerPatch", "tuitypes.RunnerPatch"),
    ("control.RuntimeStatus", "tuitypes.RuntimeStatus"),
    ("control.RuntimeMode", "tuitypes.RuntimeMode"),
    ("control.LogEntry", "tuitypes.LogEntry"),
    ("control.TaskCancellation", "tuitypes.TaskCancellation"),
    ("control.BackendOverrideRequest", "tuitypes.BackendOverrideRequest"),
    ("control.BackendOverrideResult", "tuitypes.BackendOverrideResult"),
    ("control.BackendOverrideDisable", "tuitypes.BackendOverrideDisable"),
    ("control.BackendOverrideEnable", "tuitypes.BackendOverrideEnable"),
    ("control.BackendOverrideClear", "tuitypes.BackendOverrideClear"),
    ("control.MaintenanceResetConfirmation", "tuitypes.MaintenanceResetConfirmation"),
    ("control.RuntimeDeleteConfirmation", "tuitypes.RuntimeDeleteConfirmation"),
    ("control.ModelDeleteConfirmation", "tuitypes.ModelDeleteConfirmation"),
    ("control.NewOperations", "tuitypes.NewOperations"),
    ("control.NewBackendOverrides", "tuitypes.NewBackendOverrides"),
    # ─── catalog ───
    ("catalog.Catalog", "tuitypes.ModelCatalog"),
    ("catalog.Entry", "tuitypes.CatalogEntry"),
    ("catalog.State", "tuitypes.CatalogState"),
    ("catalog.DownloadRequest", "tuitypes.DownloadRequest"),
    ("catalog.DownloadSource", "tuitypes.DownloadSource"),
    ("catalog.StatePresent", "tuitypes.StatePresent"),
    ("catalog.StateMissing", "tuitypes.StateMissing"),
    ("catalog.StateError", "tuitypes.StateError"),
    ("catalog.StateDownloading", "tuitypes.StateDownloading"),
    ("catalog.DownloadSourceNextcloud", "tuitypes.DownloadSourceNextcloud"),
    ("catalog.NewDefault", "tuitypes.NewDefaultCatalog"),
    ("catalog.WithBaseURL", "tuitypes.CatalogWithBaseURL"),
    ("catalog.WithEntrySHA256", "tuitypes.CatalogWithEntrySHA"),
    ("catalog.DefaultSetupModelIDs", "tuitypes.DefaultSetupModelIDs"),
    # ─── store ───
    ("store.CommandBus", "tuitypes.CommandBus"),
    ("store.AppState", "tuitypes.AppState"),
    ("store.TaskID", "tuitypes.TaskID"),
    ("store.Task", "tuitypes.Task"),
    ("store.TaskKind", "tuitypes.TaskKind"),
    ("store.TaskStatus", "tuitypes.TaskStatus"),
    ("store.TaskProgress", "tuitypes.TaskProgress"),
    ("store.StatePath", "tuitypes.StatePath"),
    ("store.ActionID", "tuitypes.ActionID"),
    ("store.ActionEnvelope", "tuitypes.ActionEnvelope"),
    ("store.TaskPending", "tuitypes.TaskPending"),
    ("store.TaskRunning", "tuitypes.TaskRunning"),
    ("store.TaskFailed", "tuitypes.TaskFailed"),
    ("store.TaskCancelled", "tuitypes.TaskCancelled"),
    ("store.ActionTypeSelectTab", "tuitypes.ActionTypeSelectTab"),
    ("store.ActionTypeSelectChatSession", "tuitypes.ActionTypeSelectChatSession"),
    ("store.ActionTypeNewChatSession", "tuitypes.ActionTypeNewChatSession"),
    ("store.ActionTypeCloseChatSession", "tuitypes.ActionTypeCloseChatSession"),
    ("store.ActionTypeUpdateChatSession", "tuitypes.ActionTypeUpdateChatSession"),
    ("store.ActionTypeWizard", "tuitypes.ActionTypeWizard"),
    ("store.ActionTypeRenameChatSession", "tuitypes.ActionTypeRenameChatSession"),
    ("store.ActionTypeTaskCreate", "tuitypes.ActionTypeTaskCreate"),
    ("store.ActionTypeTaskComplete", "tuitypes.ActionTypeTaskComplete"),
    ("store.ActionTypeTaskFail", "tuitypes.ActionTypeTaskFail"),
    ("store.ActionTypeTaskCancel", "tuitypes.ActionTypeTaskCancel"),
    ("store.SelectTabPayload", "tuitypes.SelectTabPayload"),
    ("store.SelectChatSessionPayload", "tuitypes.SelectChatSessionPayload"),
    ("store.NewChatSessionPayload", "tuitypes.NewChatSessionPayload"),
    ("store.RenameChatSessionPayload", "tuitypes.RenameChatSessionPayload"),
    ("store.CloseChatSessionPayload", "tuitypes.CloseChatSessionPayload"),
    ("store.UpdateChatSessionPayload", "tuitypes.UpdateChatSessionPayload"),
    ("store.WizardStatePayload", "tuitypes.WizardStatePayload"),
    ("store.WizardState", "tuitypes.WizardState"),
    ("store.TaskCreatePayload", "tuitypes.TaskCreatePayload"),
    ("store.TaskCompletePayload", "tuitypes.TaskCompletePayload"),
    ("store.TaskFailPayload", "tuitypes.TaskFailPayload"),
    ("store.TaskCancelPayload", "tuitypes.TaskCancelPayload"),
    ("store.ChatSession", "tuitypes.ChatSession"),
    ("store.ChatMessage", "tuitypes.ChatMessage"),
    ("store.ChatSettingsState", "tuitypes.ChatSettingsState"),
    ("store.ChatMessageStatusPartial", "tuitypes.ChatMessageStatusPartial"),
    ("store.ChatMessageStatusFinal", "tuitypes.ChatMessageStatusFinal"),
    ("store.ChatMessageStatusError", "tuitypes.ChatMessageStatusError"),
    ("store.ChatMessageStatusInterrupted", "tuitypes.ChatMessageStatusInterrupted"),
    ("store.SourceTUI", "tuitypes.SourceTUI"),
    ("store.SourceSystem", "tuitypes.SourceSystem"),
    ("store.ErrChatRevisionConflict", "tuitypes.ErrChatRevisionConflict"),
    ("store.MustPayload", "tuitypes.MustPayload"),
    ("store.EffectiveSettings", "tuitypes.EffectiveSettings"),
    ("store.SelectActiveTab", "tuitypes.SelectActiveTab"),
    ("store.NewCommandBus", "tuitypes.NewCommandBus"),
    # ─── launch ───
    ("launch.Service", "tuitypes.LaunchService"),
    ("launch.Config", "tuitypes.LaunchConfig"),
    ("launch.Plan", "tuitypes.LaunchPlan"),
    ("launch.PlanInput", "tuitypes.LaunchPlanInput"),
    ("launch.Discovery", "tuitypes.LaunchDiscovery"),
    ("launch.Device", "tuitypes.LaunchDevice"),
    ("launch.RuntimeVariant", "tuitypes.LaunchRuntimeVariant"),
    ("launch.Profile", "tuitypes.LaunchProfile"),
    ("launch.ProfileKey", "tuitypes.LaunchProfileKey"),
    ("launch.Selection", "tuitypes.LaunchSelection"),
    ("launch.Option", "tuitypes.LaunchCLIOption"),
    ("launch.RuntimeVariantCache", "tuitypes.RuntimeVariantCache"),
    ("launch.BackendStatusCache", "tuitypes.BackendStatusCache"),
    ("launch.RuntimeLiteRT", "tuitypes.RuntimeLiteRT"),
    ("launch.RuntimeLlamaCPP", "tuitypes.RuntimeLlamaCPP"),
    ("launch.LiteRTBackends", "tuitypes.LiteRTBackends"),
    ("launch.LlamaBackends", "tuitypes.LlamaBackends"),
    ("launch.RoleMain", "tuitypes.RoleMain"),
    ("launch.RoleEmbedding", "tuitypes.RoleEmbedding"),
    ("launch.RoleReranking", "tuitypes.RoleReranking"),
    ("launch.OffloadAll", "tuitypes.OffloadAll"),
    ("launch.OffloadFit", "tuitypes.OffloadFit"),
    ("launch.NewService", "tuitypes.LaunchNewService"),
    ("launch.VisibleBackends", "tuitypes.LaunchVisibleBackends"),
    ("launch.AvailableLlamaBackends", "tuitypes.LaunchAvailableLlamaBackends"),
    ("launch.FilterRuntimeVariants", "tuitypes.LaunchFilterRuntimeVariants"),
    ("launch.ResolveBackendConfigPath", "tuitypes.LaunchResolveBackendConfigPath"),
    ("launch.LoadBackendStatus", "tuitypes.LaunchLoadBackendStatus"),
    ("launch.LoadHardwareReadiness", "tuitypes.LaunchLoadHardwareReadiness"),
    ("launch.ResolveLlamaRuntimeRoot", "tuitypes.LaunchResolveLlamaRuntimeRoot"),
    ("launch.FindRepoRoot", "tuitypes.LaunchFindRepoRoot"),
    ("launch.DiscoverLlamaRuntimeVariants", "tuitypes.LaunchDiscoverLlamaRuntimeVariants"),
    ("launch.RuntimeBackend", "tuitypes.LaunchRuntimeBackend"),
    ("launch.RuntimeBackendFamily", "tuitypes.LaunchRuntimeBackendFamily"),
    ("launch.UsesGPUBackend", "tuitypes.LaunchUsesGPUBackend"),
    ("launch.DiscoverDevices", "tuitypes.LaunchDiscoverDevices"),
    ("launch.ParseDevices", "tuitypes.LaunchParseDevices"),
    ("launch.BackendReadinessState", "tuitypes.LaunchBackendReadinessState"),
    ("launch.DisplayCommand", "tuitypes.LaunchDisplayCommand"),
    ("launch.ProfileFromSelection", "tuitypes.LaunchProfileFromSelection"),
    ("launch.NormalizeSelection", "tuitypes.LaunchNormalizeSelection"),
    ("launch.ValidRole", "tuitypes.LaunchValidRole"),
    ("launch.CompatibleModels", "tuitypes.LaunchCompatibleModels"),
    ("launch.BuildArgv", "tuitypes.LaunchBuildArgv"),
    ("launch.NextRunnerID", "tuitypes.LaunchNextRunnerID"),
    ("launch.SelectPort", "tuitypes.LaunchSelectPort"),
    ("launch.DefaultPort", "tuitypes.LaunchDefaultPort"),
    ("launch.PortIsBusy", "tuitypes.LaunchPortIsBusy"),
    ("launch.NormalizeProfile", "tuitypes.LaunchNormalizeProfile"),
    ("launch.FindProfile", "tuitypes.LaunchFindProfile"),
    ("launch.KeyForProfile", "tuitypes.LaunchKeyForProfile"),
    ("launch.UpsertProfile", "tuitypes.LaunchUpsertProfile"),
    ("launch.RemoveProfile", "tuitypes.LaunchRemoveProfile"),
    ("launch.SameProfileKey", "tuitypes.LaunchSameProfileKey"),
    ("launch.OptionLabel", "tuitypes.LaunchOptionLabel"),
    ("launch.EditableOptionsFrom", "tuitypes.LaunchEditableOptionsFrom"),
    ("launch.EditableOptions", "tuitypes.LaunchEditableOptions"),
    ("launch.OptionCatalog", "tuitypes.LaunchOptionCatalog"),
    ("launch.OptionByID", "tuitypes.LaunchOptionByID"),
    ("launch.OptionSamples", "tuitypes.LaunchOptionSamples"),
    ("launch.CustomOption", "tuitypes.LaunchCustomOption"),
    ("launch.ParseDisplayCommand", "tuitypes.LaunchParseDisplayCommand"),
    ("launch.ParseCommandArgs", "tuitypes.LaunchParseCommandArgs"),
    ("launch.DeviceCommand", "tuitypes.LaunchDeviceCommand"),
    ("launch.ErrPlanStale", "tuitypes.LaunchErrPlanStale"),
    # ─── launchrecovery ───
    ("launchrecovery.Manager", "tuitypes.LaunchRecoveryManager"),
    ("launchrecovery.Candidate", "tuitypes.LaunchRecoveryCandidate"),
    ("launchrecovery.Options", "tuitypes.LaunchRecoveryOptions"),
    ("launchrecovery.New", "tuitypes.LaunchRecoveryNew"),
    # ─── runtimeinstaller ───
    ("runtimeinstaller.Candidate", "tuitypes.RuntimeInstallCandidate"),
    ("runtimeinstaller.KindLlamaCPP", "tuitypes.KindLlamaCPP"),
    ("runtimeinstaller.SelectedLiteRTExecutable", "tuitypes.RuntimeSelectedLiteRTExecutable"),
    # ─── backendreadiness ───
    ("backendreadiness.Report", "tuitypes.BackendReadinessReport"),
    ("backendreadiness.Record", "tuitypes.BackendReadinessRecord"),
    ("backendreadiness.StateAvailable", "tuitypes.BackendStateAvailable"),
    ("backendreadiness.StateLikely", "tuitypes.BackendStateLikely"),
    ("backendreadiness.StateMissing", "tuitypes.BackendStateMissing"),
    ("backendreadiness.StateUnsupported", "tuitypes.BackendStateUnsupported"),
    ("backendreadiness.StateUnknown", "tuitypes.BackendStateUnknown"),
    # ─── hardware ───
    ("hardware.Inventory", "tuitypes.HardwareInventory"),
    ("hardware.CPUInfo", "tuitypes.CPUInfo"),
    # ─── runtimeconfig ───
    ("runtimeconfig.Status", "tuitypes.RuntimeConfigStatus"),
    # ─── backendprobe ───
    ("backendprobe.Request", "tuitypes.BackendProbeRequest"),
    # ─── benchmark ───
    ("benchmark.Report", "tuitypes.BenchmarkReport"),
    ("benchmark.DatasetName", "tuitypes.BenchmarkDatasetName"),
    ("benchmark.DocumentCount", "tuitypes.BenchmarkDocumentCount"),
    ("benchmark.QueryCount", "tuitypes.BenchmarkQueryCount"),
    # ─── platform ───
    ("platform.ApplicationHome", "tuitypes.PlatformApplicationHome"),
    ("platform.HostConfigurationService", "tuitypes.PlatformHostConfigurationService"),
]
REPL.sort(key=lambda x: -len(x[0]))

FORBIDDEN_IMPORTS = [
    '"g0litellama/internal/control"',
    '"g0litellama/internal/catalog"',
    '"g0litellama/internal/store"',
    '"g0litellama/internal/launch"',
    '"g0litellama/internal/launchrecovery"',
    '"g0litellama/internal/runtimeinstaller"',
    '"g0litellama/internal/backendreadiness"',
    '"g0litellama/internal/hardware"',
    '"g0litellama/internal/runtimeconfig"',
    '"g0litellama/internal/backendprobe"',
    '"g0litellama/internal/benchmark"',
    '"g0litellama/internal/platform"',
]


def process_file(path):
    with open(path, 'r', encoding='utf-8') as f:
        text = f.read()
    original = text

    for old, new in REPL:
        text = text.replace(old, new)

    lines = text.split('\n')
    out = []
    i = 0
    while i < len(lines):
        line = lines[i]
        stripped = line.strip()

        if stripped == 'import (':
            out.append(line)
            i += 1
            has_tuitypes = False
            saved = []
            while i < len(lines):
                bline = lines[i]
                bstripped = bline.strip()
                if bstripped == ')':
                    if not has_tuitypes and 'tuitypes.' in text:
                        already = any('"g0litellama/pkg/tuitypes"' in s for s in saved)
                        if not already:
                            saved.append('\t"g0litellama/pkg/tuitypes"')
                    out.extend(saved)
                    out.append(bline)
                    i += 1
                    break
                if '"g0litellama/pkg/tuitypes"' in bstripped:
                    has_tuitypes = True
                if not any(fi in bstripped for fi in FORBIDDEN_IMPORTS):
                    saved.append(bline)
                i += 1
            continue

        if stripped.startswith('import "') and any(fi in stripped for fi in FORBIDDEN_IMPORTS):
            i += 1
            continue

        out.append(line)
        i += 1

    text = '\n'.join(out)
    if text != original:
        with open(path, 'w', encoding='utf-8') as f:
            f.write(text)
        return True
    return False


def main():
    changed = 0
    for root, dirs, files in os.walk(TUI_DIR):
        for fname in sorted(files):
            if fname.endswith('.go') and not fname.endswith('_test.go'):
                path = os.path.join(root, fname)
                if process_file(path):
                    changed += 1
                    print(f"  -> {os.path.relpath(path, ROOT)}")
    print(f"\nChanged {changed} files.")

if __name__ == '__main__':
    main()
