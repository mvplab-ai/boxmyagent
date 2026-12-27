package inference

import (
	"encoding/json"
	"strings"
)

func chatRequest(r Request, local bool) object {
	messages := []object{}
	if r.System != "" {
		messages = append(messages, object{"role": "system", "content": r.System})
	}
	for _, m := range r.Messages {
		v := object{"role": m.Role, "content": m.Content}
		if m.Role == "tool" {
			v["tool_call_id"] = m.ToolCallID
		}
		if len(m.Calls) > 0 {
			calls := []object{}
			for _, call := range m.Calls {
				f := object{"name": call.Name, "arguments": string(call.Arguments)}
				calls = append(calls, object{"type": "function", "id": call.ID, "function": f})
			}
			v["tool_calls"] = calls
		}
		messages = append(messages, v)
	}
	wire := object{"model": r.Model, "messages": messages, "stream": false, "max_completion_tokens": r.MaxTokens}
	if local {
		// Ollama supports disabling thinking for boolean-capable models.
		wire["reasoning_effort"] = "none"
		wire["temperature"] = 0
	}
	if len(r.Tools) > 0 {
		tools := []object{}
		for _, name := range r.Tools {
			d := definitions[name]
			f := object{"name": name, "description": d.description, "parameters": d.schema(), "strict": true}
			tools = append(tools, object{"type": "function", "function": f})
		}
		wire["tools"] = tools
	}
	return wire
}

func parseChat(b []byte) (Response, error) {
	var v struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Role, Content, Refusal string
				Calls                  []struct {
					ID, Type string
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
		}
		Usage struct {
			Input  int `json:"prompt_tokens"`
			Output int `json:"completion_tokens"`
		}
	}
	if json.Unmarshal(b, &v) != nil || len(v.Choices) != 1 {
		return Response{}, ErrInvalidResponse
	}
	c := v.Choices[0]
	if c.Finish == "length" {
		return Response{}, ErrLimit
	}
	if c.Message.Role != "assistant" || c.Message.Refusal != "" || c.Finish != "stop" && c.Finish != "tool_calls" || c.Finish == "tool_calls" && len(c.Message.Calls) == 0 {
		return Response{}, ErrInvalidResponse
	}
	out := Response{Content: c.Message.Content, InputTokens: v.Usage.Input, OutputTokens: v.Usage.Output}
	for _, call := range c.Message.Calls {
		if call.Type != "function" {
			return Response{}, ErrInvalidResponse
		}
		out.Calls = append(out.Calls, Call{call.ID, call.Function.Name, json.RawMessage(call.Function.Arguments)})
	}
	return out, nil
}

func messagesRequest(r Request) object {
	messages := []object{}
	for i := 0; i < len(r.Messages); i++ {
		m := r.Messages[i]
		blocks := []object{}
		if m.Role == "tool" {
			// Anthropic requires the complete group of tool results immediately
			// after the assistant's tool_use blocks, in a single user message.
			for {
				blocks = append(blocks, object{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": m.Content})
				if i+1 >= len(r.Messages) || r.Messages[i+1].Role != "tool" {
					break
				}
				i++
				m = r.Messages[i]
			}
			m.Role = "user"
		} else {
			if m.Content != "" {
				blocks = append(blocks, object{"type": "text", "text": m.Content})
			}
			for _, call := range m.Calls {
				blocks = append(blocks, object{"type": "tool_use", "id": call.ID, "name": call.Name, "input": call.Arguments})
			}
		}
		messages = append(messages, object{"role": m.Role, "content": blocks})
	}
	wire := object{"model": r.Model, "messages": messages, "max_tokens": r.MaxTokens, "stream": false}
	if r.System != "" {
		wire["system"] = r.System
	}
	if len(r.Tools) > 0 {
		tools := []object{}
		for _, name := range r.Tools {
			d := definitions[name]
			tools = append(tools, object{"name": name, "description": d.description, "input_schema": d.schema()})
		}
		wire["tools"] = tools
	}
	return wire
}

func parseMessages(b []byte) (Response, error) {
	var v struct {
		Type, Role string
		Finish     string `json:"stop_reason"`
		Content    []struct {
			Type, Text, ID, Name string
			Input                json.RawMessage
		}
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		}
	}
	if json.Unmarshal(b, &v) != nil || v.Type != "message" || v.Role != "assistant" {
		return Response{}, ErrInvalidResponse
	}
	if v.Finish == "max_tokens" || v.Finish == "model_context_window_exceeded" {
		return Response{}, ErrLimit
	}
	if v.Finish != "end_turn" && v.Finish != "stop_sequence" && v.Finish != "tool_use" {
		return Response{}, ErrInvalidResponse
	}
	out := Response{InputTokens: v.Usage.Input, OutputTokens: v.Usage.Output}
	var text strings.Builder
	for _, block := range v.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			out.Calls = append(out.Calls, Call{block.ID, block.Name, block.Input})
		case "thinking", "redacted_thinking":
		default:
			return Response{}, ErrInvalidResponse
		}
	}
	if (v.Finish == "tool_use") != (len(out.Calls) > 0) {
		return Response{}, ErrInvalidResponse
	}
	out.Content = text.String()
	return out, nil
}
