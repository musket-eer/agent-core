package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"agent-core/internal/llm/utils"
	"agent-core/internal/prompt"
	"agent-core/internal/videos"
)

const courseVideoRelevanceEndpoint = "/videos/youtube/relevance"

type courseVideoContext struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Objectives  []string `json:"objectives"`
}

func judgeCourseVideos(ctx context.Context, course courseVideoContext, candidates []videos.Video) ([]videos.Video, error) {
	guide, err := prompt.GetPrompt("courseVideoRelevancePrompt")
	if err != nil {
		return nil, err
	}
	type evidence struct {
		VideoID     string `json:"videoId"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	items := make([]evidence, 0, len(candidates))
	byID := make(map[string]videos.Video, len(candidates))
	for _, candidate := range candidates {
		if _, duplicate := byID[candidate.VideoID]; duplicate {
			continue
		}
		description := []rune(candidate.Description)
		if len(description) > 600 {
			description = description[:600]
		}
		items = append(items, evidence{candidate.VideoID, candidate.Title, string(description)})
		byID[candidate.VideoID] = candidate
	}
	source, err := json.Marshal(struct {
		Course     courseVideoContext `json:"course"`
		Candidates []evidence         `json:"candidates"`
	}{course, items})
	if err != nil {
		return nil, err
	}
	output, err := queuedConfiguredCall(ctx, courseVideoRelevanceEndpoint, map[string]any{
		"max_tokens":      4096,
		"response_format": map[string]any{"type": "json_object"},
		"messages": []Message{
			{Role: "system", Content: guide},
			{Role: "user", Content: string(source)},
		},
	})
	if err != nil {
		return nil, err
	}
	var verdict struct {
		Decisions []struct {
			VideoID  string `json:"videoId"`
			Relevant *bool  `json:"relevant"`
			Reason   string `json:"reason"`
		} `json:"decisions"`
	}
	if json.Unmarshal([]byte(utils.CleanJSONResponse(output)), &verdict) != nil || len(verdict.Decisions) != len(byID) {
		return nil, errors.New("incomplete video relevance decisions")
	}
	matches := make([]videos.Video, 0, len(byID))
	for _, decision := range verdict.Decisions {
		video, found := byID[decision.VideoID]
		reason := strings.TrimSpace(decision.Reason)
		if !found || decision.Relevant == nil || reason == "" {
			return nil, errors.New("invalid video relevance decision")
		}
		delete(byID, decision.VideoID)
		if *decision.Relevant {
			video.RelevanceReason = reason
			matches = append(matches, video)
		}
	}
	return matches, nil
}
