package store

import "strings"

const (
	ChatMessageStatusFinal       = "final"
	ChatMessageStatusPartial     = "partial"
	ChatMessageStatusInterrupted = "interrupted"
	ChatMessageStatusError       = "error"
)

// MigrateChatState upgrades the persisted chat projection without touching
// any other AppState domain. It is deterministic and idempotent so replaying
// an already-migrated snapshot cannot duplicate or discard sessions.
func MigrateChatState(state AppState) AppState {
	state = cloneAppState(state)
	if state.Chat.Version > ChatStateVersion {
		return state
	}

	legacy := state.Chat.Version < ChatStateVersion
	settings := EffectiveSettings(state)
	state.Chat.Version = ChatStateVersion
	for id, session := range state.Chat.Sessions {
		if strings.TrimSpace(session.ID) == "" || session.ID != id {
			session.ID = id
		}
		if session.Revision == 0 {
			session.Revision = 1
		}
		if strings.TrimSpace(session.TargetRole) == "" {
			session.TargetRole = settings.ChatDefaults.TargetRole
		}
		if session.TargetRole == "" {
			session.TargetRole = "main"
		}
		if legacy {
			session.Stream = settings.ChatDefaults.Stream
		}
		session.ReasoningEffort, session.Thinking = canonicalChatReasoning(session.ReasoningEffort, session.Thinking)
		if strings.TrimSpace(session.Status) == "" {
			session.Status = "idle"
		}

		inFlight := session.Busy || session.Status == "processing" || session.Status == "responding"
		for index := range session.Messages {
			message := &session.Messages[index]
			if message.Status == "" {
				if message.Role == "error" {
					message.Status = ChatMessageStatusError
				} else {
					message.Status = ChatMessageStatusFinal
				}
			}
			if message.Status == ChatMessageStatusPartial {
				inFlight = true
			}
		}
		if inFlight {
			markInterruptedAssistant(&session)
			session.Busy = false
			session.Status = ChatMessageStatusInterrupted
			session.AssistantIndex = -1
		}
		state.Chat.Sessions[id] = session
	}

	if _, ok := state.Chat.Sessions[state.Chat.ActiveSessionID]; !ok {
		state.Chat.ActiveSessionID = ""
		if sessions := sortedStoreChatSessions(state.Chat.Sessions); len(sessions) > 0 {
			state.Chat.ActiveSessionID = sessions[0].ID
		}
	}
	return state
}

func canonicalChatReasoning(effort string, thinking bool) (string, bool) {
	effort = strings.ToLower(strings.TrimSpace(effort))
	switch effort {
	case "none":
		return effort, false
	case "minimal", "low", "medium", "high", "xhigh":
		return effort, true
	default:
		return "", thinking
	}
}

func markInterruptedAssistant(session *ChatSession) bool {
	index := session.AssistantIndex
	if index < 0 || index >= len(session.Messages) || session.Messages[index].Role != "assistant" {
		index = -1
		for candidate := len(session.Messages) - 1; candidate >= 0; candidate-- {
			if session.Messages[candidate].Role == "assistant" && session.Messages[candidate].Status == ChatMessageStatusPartial {
				index = candidate
				break
			}
		}
	}
	if index >= 0 {
		session.Messages[index].Status = ChatMessageStatusInterrupted
		return true
	}
	return false
}
