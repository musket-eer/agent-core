package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"

	"agent-core/internal/llm/configs"
)

func callProviderAPI(ctx context.Context, provider, model, key, endpoint string, payload map[string]any) (string, error) {
	var messages []Message
	if supplied, ok := payload["messages"]; ok {
		encoded, err := json.Marshal(supplied)
		if err != nil || json.Unmarshal(encoded, &messages) != nil {
			return "", invalidProviderResponse()
		}
	} else if input, ok := payload["input"].(map[string]string); ok && input["prompt"] != "" {
		messages = []Message{{Role: "user", Content: input["prompt"]}}
	}
	if len(messages) == 0 {
		return "", invalidProviderResponse()
	}
	if contract, ok := teachingContracts[endpoint]; ok {
		messages = append([]Message{{Role: "system", Content: contract.instruction() + "\n" + groundingPolicy + "\n" + conversationInstruction(endpoint)}}, messages...)
	}
	cfg, _ := configs.GetDeepseekConfig(endpoint)
	tokens, _ := payload["max_tokens"].(int)
	if tokens < 1 {
		tokens = cfg.MaxTokens
	}
	if tokens < 1 {
		tokens = 2048
	}

	headers := make(http.Header)
	var url string
	body := map[string]any{"model": model, "messages": messages}
	switch provider {
	case "openai":
		url = "https://api.openai.com/v1/chat/completions"
		headers.Set("Authorization", "Bearer "+key)
		body["max_completion_tokens"] = tokens
		if format, ok := payload["response_format"]; ok {
			body["response_format"] = format
		}
	case "anthropic":
		url = "https://api.anthropic.com/v1/messages"
		headers.Set("x-api-key", key)
		headers.Set("anthropic-version", "2023-06-01")
		body["max_tokens"] = tokens
		var system []string
		var turns []Message
		for _, message := range messages {
			if message.Role == "system" {
				system = append(system, message.Content)
				continue
			}
			turns = append(turns, message)
		}
		body["messages"] = turns
		if len(system) > 0 {
			body["system"] = strings.Join(system, "\n\n")
		}
	default:
		return "", connectionError("PROVIDER_UNSUPPORTED", "Unsupported provider", 422)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", invalidProviderResponse()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", connectionError("PROVIDER_UNAVAILABLE", "Provider request unavailable. Retry", 503)
	}
	req.Header = headers
	req.Header.Set("Content-Type", "application/json")
	res, err := externalHTTP.Do(req)
	if err != nil {
		return "", connectionError("PROVIDER_UNAVAILABLE", "Provider request failed. Retry", 503)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var failure struct {
			Error struct {
				Type string `json:"type"`
				Code string `json:"code"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&failure)
		if failure.Error.Code == "insufficient_quota" || failure.Error.Type == "billing_error" {
			return "", connectionError("PROVIDER_BILLING", "Check provider billing", 422)
		}
		return "", providerHTTPError(res.StatusCode)
	}
	var response struct {
		Choices []struct {
			Message      Message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
			InputTokens      int `json:"input_tokens"`
			OutputTokens     int `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&response) != nil {
		return "", invalidProviderResponse()
	}
	if learner := requestLearner(ctx); learner != nil {
		input, output := response.Usage.InputTokens, response.Usage.OutputTokens
		if provider == "openai" {
			input, output = response.Usage.PromptTokens, response.Usage.CompletionTokens
		}
		if input > 0 || output > 0 {
			log.Printf("provider_usage operation=%s stage=%s provider=%s input_tokens=%d output_tokens=%d", learner.operationID, endpoint, provider, input, output)
		}
	}
	if endpoint == courseCreationGenerateEndpoint {
		truncated := response.StopReason == "max_tokens" ||
			(len(response.Choices) > 0 && response.Choices[0].FinishReason == "length")
		if truncated {
			return "", connectionError("PROVIDER_INVALID_OUTPUT", "The course outline was cut off. Narrow the scope or ask for fewer units, then retry.", 502)
		}
	}
	var content strings.Builder
	switch provider {
	case "openai":
		if len(response.Choices) > 0 && response.Choices[0].FinishReason == "stop" {
			content.WriteString(response.Choices[0].Message.Content)
		}
	case "anthropic":
		if response.StopReason == "end_turn" || response.StopReason == "stop_sequence" {
			for _, block := range response.Content {
				if block.Type == "text" {
					content.WriteString(block.Text)
				}
			}
		}
	}
	if strings.TrimSpace(content.String()) == "" {
		return "", invalidProviderResponse()
	}
	return content.String(), nil
}
