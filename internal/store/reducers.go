package store

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"
)

// Action types for the UI domain.
const (
	ActionTypeSelectTab          ActionType = "ui:select-tab"
	ActionTypeWizard             ActionType = "wizard:state"
	ActionTypeSettingsUpdate     ActionType = "settings:update"
	ActionTypePrepareInteractive ActionType = "system:prepare-interactive"
)

// SelectTabPayload is the payload for a tab selection action.
type SelectTabPayload struct {
	TabID string `json:"tab_id"`
}

// WizardStatePayload carries the full wizard configuration snapshot.
type WizardStatePayload struct {
	Runtime         string            `json:"runtime,omitempty"`
	Backend         string            `json:"backend,omitempty"`
	Role            string            `json:"role,omitempty"`
	OptionOverrides map[string]string `json:"optionOverrides,omitempty"`
	Profile         WizardState       `json:"profile,omitempty"`
	ResetProfile    bool              `json:"resetProfile,omitempty"`
}

type SettingsUpdatePayload struct {
	ChatDefaults   *ChatSettingsPatch   `json:"chatDefaults,omitempty"`
	WizardDefaults *WizardSettingsPatch `json:"wizardDefaults,omitempty"`
	WizardProfiles *[]WizardState       `json:"wizardProfiles,omitempty"`
	UI             *UISettingsPatch     `json:"ui,omitempty"`
}

type ChatSettingsPatch struct {
	TargetRole string `json:"targetRole,omitempty"`
	Stream     *bool  `json:"stream,omitempty"`
	Thinking   *bool  `json:"thinking,omitempty"`
}

type WizardSettingsPatch struct {
	Runtime         string            `json:"runtime,omitempty"`
	Backend         string            `json:"backend,omitempty"`
	Role            string            `json:"role,omitempty"`
	Device          string            `json:"device,omitempty"`
	Variant         string            `json:"variant,omitempty"`
	ModelID         string            `json:"modelId,omitempty"`
	OffloadMode     string            `json:"offloadMode,omitempty"`
	OptionOverrides map[string]string `json:"optionOverrides,omitempty"`
	CustomArgs      []string          `json:"customArgs,omitzero"`
	RemovedDefaults []string          `json:"removedDefaults,omitzero"`
}

type UISettingsPatch struct {
	ActiveTab string `json:"activeTab,omitempty"`
}

// RootReduce routes actions to domain reducers and manages cross-domain
// coordination. It always increments the state revision for accepted actions.
func RootReduce(state AppState, action ActionEnvelope) AppState {
	state.Revision++

	switch action.Type {
	case ActionTypeSelectTab:
		return reduceSelectTab(state, action)
	case ActionTypeNewChatSession, ActionTypeSelectChatSession, ActionTypeRenameChatSession, ActionTypeCloseChatSession, ActionTypeUpdateChatSession:
		return ReduceChat(state, action)
	case ActionTypeProxyRequestStart:
		return ReduceProxy(state, action)
	case ActionTypeProxyResponseChunk:
		return ReduceProxy(state, action)
	case ActionTypeProxyResponseEnd:
		return ReduceProxy(state, action)
	case ActionTypeProxyResponseError:
		return ReduceProxy(state, action)
	case ActionTypeWizard:
		return ReduceWizard(state, action)
	case ActionTypeSettingsUpdate:
		return ReduceSettings(state, action)
	case ActionTypeModelSuggestionDismiss:
		return reduceModelSuggestionDismiss(state, action)
	case ActionTypePrepareInteractive:
		return reducePrepareInteractive(state)
	case ActionTypeProjectionRefresh:
		return ReduceProjectionRefresh(state, action)
	case ActionTypeRunnerRegistrySet:
		return reduceRunnerRegistry(state, action)
	case ActionTypeTaskCreate, ActionTypeTaskProgress, ActionTypeTaskComplete, ActionTypeTaskFail, ActionTypeTaskCancel, ActionTypeRunnerStart:
		return ReduceTasks(state, action)
	default:
		return state
	}
}

func reduceModelSuggestionDismiss(state AppState, action ActionEnvelope) AppState {
	var payload ModelSuggestionDismissPayload
	if err := json.Unmarshal(action.Payload, &payload); err == nil && payload.ID != "" &&
		!slices.Contains(state.DismissedModelSuggestions, payload.ID) {
		state.DismissedModelSuggestions = append(state.DismissedModelSuggestions, payload.ID)
	}
	return state
}

func reducePrepareInteractive(state AppState) AppState {
	state.Runners = RunnersState{}
	state.Models = ModelsState{}
	state.Runtime = RuntimeState{}
	state.Tasks = TaskState{}
	state.Wizard = state.Settings.WizardDefaults
	state.UI.ActiveTab = state.Settings.UI.ActiveTab
	return state
}

func reduceSelectTab(state AppState, action ActionEnvelope) AppState {
	var p SelectTabPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	state.UI.ActiveTab = p.TabID
	if state.Settings.Version == SettingsVersion {
		state.Settings.UI.ActiveTab = p.TabID
	}
	return state
}

func reduceRunnerRegistry(state AppState, action ActionEnvelope) AppState {
	var payload RunnerRegistrySetPayload
	if err := json.Unmarshal(action.Payload, &payload); err != nil {
		return state
	}
	state.RunnerRegistry = cloneRunnerRegistry(payload.Registry)
	return state
}

// ReduceProjectionRefresh commits server-observed read-model projections.
func ReduceProjectionRefresh(state AppState, action ActionEnvelope) AppState {
	var p ProjectionRefreshPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	if p.Runners != nil {
		state.Runners = *p.Runners
	}
	if p.Models != nil {
		state.Models = *p.Models
	}
	if p.Runtime != nil {
		state.Runtime = *p.Runtime
	}
	return state
}

// ReduceChat handles Chat-domain actions and proxy observations that create
// or update chat sessions.
func ReduceChat(state AppState, action ActionEnvelope) AppState {
	switch action.Type {
	case ActionTypeNewChatSession:
		return reduceChatNewSession(state, action)
	case ActionTypeSelectChatSession:
		return reduceChatSelectSession(state, action)
	case ActionTypeRenameChatSession:
		return reduceChatRenameSession(state, action)
	case ActionTypeCloseChatSession:
		return reduceChatCloseSession(state, action)
	case ActionTypeUpdateChatSession:
		return reduceChatUpdateSession(state, action)
	case ActionTypeProxyRequestStart:
		return reduceChatFromProxyRequestStart(state, action)
	default:
		return state
	}
}

func reduceChatNewSession(state AppState, action ActionEnvelope) AppState {
	sessionID := string(action.ID)
	if sessionID == "" {
		// Generate a reasonable session ID from the action ID; RootReduce always
		// assigns an ID before the reducer runs so this should not happen.
		return state
	}
	if state.Chat.Sessions == nil {
		state.Chat.Sessions = make(map[string]ChatSession)
	}
	state.Chat.Version = ChatStateVersion
	var p NewChatSessionPayload
	_ = json.Unmarshal(action.Payload, &p)
	settings := EffectiveSettings(state).ChatDefaults
	source := action.Source
	if source == "" {
		source = SourceTUI
	}
	session := ChatSession{
		ID:             sessionID,
		Revision:       1,
		Label:          strings.TrimSpace(p.Label),
		Source:         source,
		TargetRole:     settings.TargetRole,
		Stream:         settings.Stream,
		Thinking:       p.Thinking,
		Status:         "idle",
		ScrollPinned:   true,
		AssistantIndex: -1,
		CreatedAt:      action.Time,
		UpdatedAt:      action.Time,
	}
	state.Chat.Sessions[sessionID] = session
	state.Chat.ActiveSessionID = sessionID
	return state
}

func reduceChatSelectSession(state AppState, action ActionEnvelope) AppState {
	var p SelectChatSessionPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	if _, ok := state.Chat.Sessions[p.ID]; !ok {
		return state
	}
	state.Chat.ActiveSessionID = p.ID
	return state
}

func reduceChatRenameSession(state AppState, action ActionEnvelope) AppState {
	var p RenameChatSessionPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	session, ok := state.Chat.Sessions[p.ID]
	if !ok {
		return state
	}
	session.Label = strings.TrimSpace(p.Label)
	session.Revision++
	session.UpdatedAt = action.Time
	state.Chat.Sessions[p.ID] = session
	return state
}

func reduceChatCloseSession(state AppState, action ActionEnvelope) AppState {
	var p CloseChatSessionPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	if _, ok := state.Chat.Sessions[p.ID]; !ok {
		return state
	}
	delete(state.Chat.Sessions, p.ID)
	sessions := sortedStoreChatSessions(state.Chat.Sessions)
	if len(sessions) == 0 {
		id := string(action.ID)
		if id == "" || id == p.ID {
			id = "chat-session"
		}
		state.Chat.Sessions[id] = ChatSession{
			ID:             id,
			Revision:       1,
			Source:         SourceTUI,
			TargetRole:     "main",
			Stream:         true,
			Status:         "idle",
			ScrollPinned:   true,
			AssistantIndex: -1,
			CreatedAt:      action.Time,
			UpdatedAt:      action.Time,
		}
		state.Chat.ActiveSessionID = id
		return state
	}
	if state.Chat.ActiveSessionID != p.ID {
		return state
	}
	state.Chat.ActiveSessionID = sessions[0].ID
	return state
}

func sortedStoreChatSessions(sessions map[string]ChatSession) []ChatSession {
	out := make([]ChatSession, 0, len(sessions))
	for _, session := range sessions {
		out = append(out, session)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func localStoreChatSessions(sessions map[string]ChatSession) []ChatSession {
	return sortedStoreChatSessions(sessions)
}

func reduceChatUpdateSession(state AppState, action ActionEnvelope) AppState {
	var p UpdateChatSessionPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(action.Payload, &fields); err != nil {
		return state
	}
	session, ok := state.Chat.Sessions[p.ID]
	if !ok {
		return state
	}
	if _, present := fields["label"]; present {
		session.Label = strings.TrimSpace(p.Label)
	}
	if _, present := fields["runnerId"]; present {
		session.RunnerID = strings.TrimSpace(p.RunnerID)
	}
	if _, present := fields["messages"]; present {
		session.Messages = append([]ChatMessage(nil), p.Messages...)
	}
	if _, present := fields["draft"]; present {
		session.Draft = p.Draft
	}
	if _, present := fields["systemPrompt"]; present {
		session.SystemPrompt = p.SystemPrompt
	}
	if _, present := fields["targetRole"]; present {
		session.TargetRole = strings.TrimSpace(p.TargetRole)
		if session.TargetRole == "" {
			session.TargetRole = "main"
		}
	}
	if _, present := fields["temperature"]; present {
		session.Temperature = cloneFloat64Pointer(p.Temperature)
	}
	if _, present := fields["topP"]; present {
		session.TopP = cloneFloat64Pointer(p.TopP)
	}
	if _, present := fields["topK"]; present {
		session.TopK = cloneIntPointer(p.TopK)
	}
	if _, present := fields["seed"]; present {
		session.Seed = cloneIntPointer(p.Seed)
	}
	if _, present := fields["maxTokens"]; present {
		session.MaxTokens = cloneIntPointer(p.MaxTokens)
	}
	if _, present := fields["stream"]; present {
		session.Stream = p.Stream
	}
	if _, present := fields["thinking"]; present {
		session.Thinking = p.Thinking
	}
	if _, present := fields["reasoningEffort"]; present {
		session.ReasoningEffort, session.Thinking = canonicalChatReasoning(p.ReasoningEffort, session.Thinking)
	}
	if _, present := fields["thinkingText"]; present {
		session.ThinkingText = p.ThinkingText
	}
	if _, present := fields["showThinking"]; present {
		session.ShowThinking = p.ShowThinking
	}
	if _, present := fields["scrollOffset"]; present {
		session.ScrollOffset = p.ScrollOffset
	}
	if _, present := fields["scrollPinned"]; present {
		session.ScrollPinned = p.ScrollPinned
	}
	if _, present := fields["busy"]; present {
		session.Busy = p.Busy
	}
	if _, present := fields["status"]; present {
		session.Status = p.Status
	}
	if _, present := fields["assistantIndex"]; present {
		session.AssistantIndex = p.AssistantIndex
	}
	session.Revision++
	session.UpdatedAt = action.Time
	state.Chat.Sessions[p.ID] = session
	return state
}

// ReduceProxy handles proxy observation actions. Chat-relevant observations
// are forwarded to ReduceChat for session management.
func ReduceProxy(state AppState, action ActionEnvelope) AppState {
	switch action.Type {
	case ActionTypeProxyRequestStart:
		return reduceProxyRequestStart(state, action)
	case ActionTypeProxyResponseChunk:
		return reduceProxyResponseChunk(state, action)
	case ActionTypeProxyResponseEnd:
		return reduceProxyResponseEnd(state, action)
	case ActionTypeProxyResponseError:
		return reduceProxyResponseError(state, action)
	default:
		return state
	}
}

func reduceProxyRequestStart(state AppState, action ActionEnvelope) AppState {
	var p ProxyRequestStartPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	// Route chat-completions request starts to the chat reducer for
	// auto-creating API sessions.
	if isChatPath(p.Path) {
		return ReduceChat(state, action)
	}
	return state
}

func reduceProxyResponseChunk(state AppState, _ ActionEnvelope) AppState {
	// Store-level chunk tracking is pass-through in this slice. The action
	// remains in the event log for debugging.
	return state
}

func reduceProxyResponseEnd(state AppState, _ ActionEnvelope) AppState {
	return state
}

func reduceProxyResponseError(state AppState, _ ActionEnvelope) AppState {
	return state
}

func reduceChatFromProxyRequestStart(state AppState, action ActionEnvelope) AppState {
	var p ProxyRequestStartPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	if !isChatPath(p.Path) {
		return state
	}
	if p.Targeted {
		return state
	}
	cid := action.CorrelationID
	if cid == "" {
		cid = action.ID
	}
	sessionID := string(cid)

	if state.Chat.Sessions == nil {
		state.Chat.Sessions = make(map[string]ChatSession)
	}
	state.Chat.Version = ChatStateVersion
	if _, exists := state.Chat.Sessions[sessionID]; !exists {
		state.Chat.Sessions[sessionID] = ChatSession{
			ID:             sessionID,
			Revision:       1,
			Source:         SourceOpenAI,
			TargetRole:     "main",
			Stream:         true,
			Status:         "idle",
			ScrollPinned:   true,
			AssistantIndex: -1,
			CreatedAt:      action.Time,
			UpdatedAt:      action.Time,
		}
	}
	if state.Chat.ActiveSessionID == "" {
		state.Chat.ActiveSessionID = sessionID
	}
	return state
}

// isChatPath returns true when path corresponds to a chat/completions route.
func isChatPath(path string) bool {
	return path == "/v1/chat/completions" || path == "/v1/chat/completions/" ||
		strings.HasPrefix(path, "/v1/chat/completions/")
}

// ReduceWizard handles wizard:state actions to persist configuration across
// process restarts.
func ReduceWizard(state AppState, action ActionEnvelope) AppState {
	switch action.Type {
	case ActionTypeWizard:
		return reduceWizardState(state, action)
	default:
		return state
	}
}

func reduceWizardState(state AppState, action ActionEnvelope) AppState {
	var p WizardStatePayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	settings := EffectiveSettings(state)
	profile := p.Profile
	if profile.Runtime == "" {
		profile = settings.WizardDefaults
		if p.Runtime != "" {
			profile.Runtime = p.Runtime
		}
		if p.Backend != "" {
			profile.Backend = p.Backend
		}
		if p.Role != "" {
			profile.Role = p.Role
		}
		if p.OptionOverrides != nil {
			profile.OptionOverrides = cloneStringMap(p.OptionOverrides)
		}
	}
	profile = normalizedWizardProfile(profile)
	settings.WizardDefaults = profile
	if p.ResetProfile {
		settings.WizardProfiles = removeWizardProfile(settings.WizardProfiles, profile)
	} else {
		settings.WizardProfiles = upsertWizardProfile(settings.WizardProfiles, profile)
	}
	state.Settings = settings
	state.Wizard = cloneWizardProfile(profile)
	return state
}

func ReduceSettings(state AppState, action ActionEnvelope) AppState {
	if action.Type != ActionTypeSettingsUpdate {
		return state
	}
	var p SettingsUpdatePayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	settings := EffectiveSettings(state)
	if p.ChatDefaults != nil {
		if p.ChatDefaults.TargetRole != "" {
			settings.ChatDefaults.TargetRole = p.ChatDefaults.TargetRole
		}
		if p.ChatDefaults.Stream != nil {
			settings.ChatDefaults.Stream = *p.ChatDefaults.Stream
		}
		if p.ChatDefaults.Thinking != nil {
			settings.ChatDefaults.Thinking = *p.ChatDefaults.Thinking
		}
	}
	if p.WizardDefaults != nil {
		if p.WizardDefaults.Runtime != "" {
			settings.WizardDefaults.Runtime = p.WizardDefaults.Runtime
		}
		if p.WizardDefaults.Backend != "" {
			settings.WizardDefaults.Backend = p.WizardDefaults.Backend
		}
		if p.WizardDefaults.Role != "" {
			settings.WizardDefaults.Role = p.WizardDefaults.Role
		}
		if p.WizardDefaults.Device != "" {
			settings.WizardDefaults.Device = p.WizardDefaults.Device
		}
		if p.WizardDefaults.Variant != "" {
			settings.WizardDefaults.Variant = p.WizardDefaults.Variant
		}
		if p.WizardDefaults.ModelID != "" {
			settings.WizardDefaults.ModelID = p.WizardDefaults.ModelID
		}
		if p.WizardDefaults.OffloadMode != "" {
			settings.WizardDefaults.OffloadMode = p.WizardDefaults.OffloadMode
		}
		if p.WizardDefaults.OptionOverrides != nil {
			settings.WizardDefaults.OptionOverrides = cloneStringMap(p.WizardDefaults.OptionOverrides)
		}
		if p.WizardDefaults.CustomArgs != nil {
			settings.WizardDefaults.CustomArgs = slices.Clone(p.WizardDefaults.CustomArgs)
		}
		if p.WizardDefaults.RemovedDefaults != nil {
			settings.WizardDefaults.RemovedDefaults = slices.Clone(p.WizardDefaults.RemovedDefaults)
		}
		settings.WizardDefaults = normalizedWizardProfile(settings.WizardDefaults)
		settings.WizardProfiles = upsertWizardProfile(settings.WizardProfiles, settings.WizardDefaults)
	}
	if p.WizardProfiles != nil {
		settings.WizardProfiles = cloneWizardProfiles(*p.WizardProfiles)
	}
	if p.UI != nil && p.UI.ActiveTab != "" {
		settings.UI.ActiveTab = p.UI.ActiveTab
	}
	state.Settings = settings
	state.Wizard = settings.WizardDefaults
	state.UI.ActiveTab = settings.UI.ActiveTab
	return state
}

func EffectiveSettings(state AppState) SettingsState {
	settings := state.Settings
	newSettings := settings.Version == 0
	hadPersistedWizard := settings.Version != 0 || state.Wizard.Runtime != "" || state.Wizard.Backend != "" || len(state.Wizard.OptionOverrides) > 0
	if settings.Version != SettingsVersion {
		settings.Version = SettingsVersion
		if settings.WizardDefaults.Runtime == "" {
			settings.WizardDefaults = state.Wizard
		}
	}
	if settings.Version == SettingsVersion {
		if newSettings {
			settings.ChatDefaults.Stream = true
		}
		if settings.ChatDefaults.TargetRole == "" {
			settings.ChatDefaults.TargetRole = "main"
		}
		if settings.WizardDefaults.Runtime == "" {
			settings.WizardDefaults.Runtime = "litert"
		}
		if settings.WizardDefaults.Backend == "" {
			settings.WizardDefaults.Backend = "cpu"
		}
		if settings.WizardDefaults.Role == "" {
			settings.WizardDefaults.Role = "main"
		}
		if settings.WizardDefaults.OffloadMode == "" {
			settings.WizardDefaults.OffloadMode = "fit-to-memory"
		}
		if settings.UI.ActiveTab == "" {
			settings.UI.ActiveTab = strOrDefault(state.UI.ActiveTab, "chat")
		}
		settings.WizardDefaults.OptionOverrides = cloneStringMapOrEmpty(settings.WizardDefaults.OptionOverrides)
		settings.WizardDefaults = normalizedWizardProfile(settings.WizardDefaults)
		if settings.WizardProfiles == nil && hadPersistedWizard {
			settings.WizardProfiles = []WizardState{cloneWizardProfile(settings.WizardDefaults)}
		}
		settings.WizardProfiles = cloneWizardProfiles(settings.WizardProfiles)
		return settings
	}
	return settings
}

func normalizedWizardProfile(profile WizardState) WizardState {
	profile.Runtime = strOrDefault(strings.TrimSpace(profile.Runtime), "litert")
	profile.Backend = strOrDefault(strings.TrimSpace(profile.Backend), "cpu")
	profile.Role = strOrDefault(strings.TrimSpace(profile.Role), "main")
	profile.Device = strings.TrimSpace(profile.Device)
	profile.Variant = strings.TrimSpace(profile.Variant)
	profile.ModelID = strings.TrimSpace(profile.ModelID)
	profile.OffloadMode = strOrDefault(strings.TrimSpace(profile.OffloadMode), "fit-to-memory")
	profile.OptionOverrides = cloneStringMapOrEmpty(profile.OptionOverrides)
	profile.CustomArgs = slices.Clone(profile.CustomArgs)
	profile.RemovedDefaults = slices.Clone(profile.RemovedDefaults)
	return profile
}

func cloneWizardProfile(profile WizardState) WizardState {
	profile.OptionOverrides = cloneStringMapOrEmpty(profile.OptionOverrides)
	profile.CustomArgs = slices.Clone(profile.CustomArgs)
	profile.RemovedDefaults = slices.Clone(profile.RemovedDefaults)
	return profile
}

func cloneWizardProfiles(profiles []WizardState) []WizardState {
	out := make([]WizardState, len(profiles))
	for i, profile := range profiles {
		out[i] = cloneWizardProfile(profile)
	}
	return out
}

func sameWizardProfile(left WizardState, right WizardState) bool {
	return strings.EqualFold(strings.TrimSpace(left.Runtime), strings.TrimSpace(right.Runtime)) &&
		strings.EqualFold(strings.TrimSpace(left.Backend), strings.TrimSpace(right.Backend)) &&
		strings.EqualFold(strings.TrimSpace(left.Device), strings.TrimSpace(right.Device)) &&
		strings.EqualFold(strings.TrimSpace(left.Role), strings.TrimSpace(right.Role))
}

func upsertWizardProfile(profiles []WizardState, profile WizardState) []WizardState {
	profile = normalizedWizardProfile(profile)
	out := removeWizardProfile(profiles, profile)
	return append(out, profile)
}

func removeWizardProfile(profiles []WizardState, profile WizardState) []WizardState {
	out := make([]WizardState, 0, len(profiles))
	for _, candidate := range profiles {
		if !sameWizardProfile(candidate, profile) {
			out = append(out, cloneWizardProfile(candidate))
		}
	}
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneStringMapOrEmpty(in map[string]string) map[string]string {
	if len(in) == 0 {
		return map[string]string{}
	}
	return cloneStringMap(in)
}

func strOrDefault(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

// ReduceTasks handles task lifecycle actions.
func ReduceTasks(state AppState, action ActionEnvelope) AppState {
	switch action.Type {
	case ActionTypeTaskCreate:
		return reduceTaskCreate(state, action)
	case ActionTypeRunnerStart:
		return reduceRunnerStartTask(state, action)
	case ActionTypeTaskProgress:
		return reduceTaskProgress(state, action)
	case ActionTypeTaskComplete:
		return reduceTaskComplete(state, action)
	case ActionTypeTaskFail:
		return reduceTaskFail(state, action)
	case ActionTypeTaskCancel:
		return reduceTaskCancel(state, action)
	default:
		return state
	}
}

func ensureTasks(state *AppState) {
	if state.Tasks.Items == nil {
		state.Tasks.Items = make(map[string]Task)
	}
}

func reduceTaskCreate(state AppState, action ActionEnvelope) AppState {
	var p TaskCreatePayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	taskID := p.TaskID
	if taskID == "" {
		taskID = TaskID(action.ID)
	}
	if taskID == "" {
		return state
	}
	status := p.Status
	if status == "" {
		status = TaskPending
	}
	ensureTasks(&state)
	task := Task{
		ID:        taskID,
		ParentID:  p.ParentID,
		Kind:      p.Kind,
		Status:    status,
		StatePath: p.StatePath,
		Summary:   p.Summary,
		Events:    []TaskEvent{},
		CreatedAt: action.Time,
		UpdatedAt: action.Time,
	}
	if p.Message != "" {
		task.Events = append(task.Events, TaskEvent{At: action.Time, Message: p.Message})
	} else {
		task.Events = append(task.Events, TaskEvent{At: action.Time, Message: "task created"})
	}
	state.Tasks.Items[string(taskID)] = task
	return state
}

func reduceRunnerStartTask(state AppState, action ActionEnvelope) AppState {
	var p RunnerStartPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil || strings.TrimSpace(p.RunnerID) == "" {
		return state
	}
	ensureTasks(&state)
	taskID := TaskID(action.ID)
	state.Tasks.Items[string(taskID)] = Task{
		ID:        taskID,
		Kind:      TaskKindRunnerStart,
		Status:    TaskRunning,
		StatePath: StatePath("runners." + p.RunnerID + ".start"),
		Summary:   "start runner " + p.RunnerID,
		Events:    []TaskEvent{{At: action.Time, Message: "runner start accepted"}},
		CreatedAt: action.Time,
		UpdatedAt: action.Time,
	}
	return state
}

func reduceTaskProgress(state AppState, action ActionEnvelope) AppState {
	var p TaskProgressPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	task, ok := state.Tasks.Items[string(p.TaskID)]
	if !ok || (task.Status != TaskPending && task.Status != TaskRunning) {
		return state
	}
	task.Status = TaskRunning
	task.Progress = p.Progress
	task.UpdatedAt = action.Time
	if msg := taskMessage(p.Message, p.Progress.Message); msg != "" {
		task.Events = append(task.Events, TaskEvent{At: action.Time, Message: msg})
	}
	state.Tasks.Items[string(p.TaskID)] = task
	return state
}

func reduceTaskComplete(state AppState, action ActionEnvelope) AppState {
	var p TaskCompletePayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	task, ok := state.Tasks.Items[string(p.TaskID)]
	if !ok {
		return state
	}
	if task.Status != TaskPending && task.Status != TaskRunning {
		return state
	}
	task.Status = TaskCompleted
	task.Progress.Percent = 100
	task.Progress.Indeterminate = false
	if task.Kind == TaskKindRuntimeInstall {
		task.Progress.Message = p.Message
	}
	task.Summary = p.Summary
	task.Error = ""
	task.UpdatedAt = action.Time
	if p.Message != "" {
		task.Events = append(task.Events, TaskEvent{At: action.Time, Message: p.Message})
	}
	state.Tasks.Items[string(p.TaskID)] = task
	return state
}

func reduceTaskFail(state AppState, action ActionEnvelope) AppState {
	var p TaskFailPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	task, ok := state.Tasks.Items[string(p.TaskID)]
	if !ok {
		return state
	}
	if task.Status != TaskPending && task.Status != TaskRunning {
		return state
	}
	task.Status = TaskFailed
	task.Error = p.Error
	task.UpdatedAt = action.Time
	if p.Message != "" {
		task.Events = append(task.Events, TaskEvent{At: action.Time, Message: p.Message})
	}
	state.Tasks.Items[string(p.TaskID)] = task
	return state
}

func reduceTaskCancel(state AppState, action ActionEnvelope) AppState {
	var p TaskCancelPayload
	if err := json.Unmarshal(action.Payload, &p); err != nil {
		return state
	}
	task, ok := state.Tasks.Items[string(p.TaskID)]
	if !ok {
		return state
	}
	if task.Status != TaskPending && task.Status != TaskRunning {
		return state
	}
	task.Status = TaskCancelled
	task.UpdatedAt = action.Time
	if p.Message != "" {
		task.Events = append(task.Events, TaskEvent{At: action.Time, Message: p.Message})
	}
	state.Tasks.Items[string(p.TaskID)] = task
	return state
}

func taskMessage(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
